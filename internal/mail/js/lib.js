// Shared helpers prepended to every amail JXA script.
// Cost model (see PERFORMANCE.md): every property read on a specifier is one
// Apple event (~10 ms). Bulk reads over a collection (msgs.sender()) cost
// ~50 µs per message. Never call .at(i) / [i] on messages in a loop: it
// re-enumerates the mailbox. Resolve individual messages with byId().

const Mail = Application('Mail');

// Rows and progress go to stderr (console.log) so Go can read them as they
// arrive and keep partial results if the run is killed at its deadline.
function emit(row) { console.log('amail-row: ' + JSON.stringify(row)); }
function progress(msg) { console.log('amail-progress: ' + msg); }

function makeDeadline(seconds) {
	const end = seconds > 0 ? Date.now() + seconds * 1000 : Infinity;
	return { expired: () => Date.now() > end };
}

const FLAG_COLORS = ['red', 'orange', 'yellow', 'green', 'blue', 'purple', 'gray'];
function flagColorName(idx) { return idx >= 0 && idx < FLAG_COLORS.length ? FLAG_COLORS[idx] : ''; }

function accountNames() { return Mail.accounts.name(); }

function findAccount(name) {
	const names = accountNames();
	const i = names.indexOf(name);
	if (i < 0) throw new Error('Account not found: ' + name + ' (accounts: ' + names.join(', ') + ')');
	return Mail.accounts.byName(name);
}

// findMailbox resolves a mailbox by exact name. With an account it looks only
// there; without one it searches every account and refuses ambiguous names.
// acc.mailboxes is Mail's flat list of every mailbox in the account, nested
// ones included, so one bulk name read covers the tree.
function findMailbox(accountName, name) {
	const accs = accountName ? [accountName] : accountNames();
	const hits = [];
	for (const an of accs) {
		const acc = findAccount(an);
		const names = acc.mailboxes.name();
		for (let j = 0; j < names.length; j++) {
			if (names[j] !== name) continue;
			// byName fails for some provider mailboxes (Gmail "All Mail");
			// fall back to the positional specifier.
			let mb = acc.mailboxes.byName(name);
			try { mb.name(); } catch (e) { mb = acc.mailboxes.at(j); }
			hits.push({ account: an, name: name, mb: mb });
		}
	}
	if (hits.length === 0) throw new Error('Mailbox not found: ' + name + (accountName ? ' in ' + accountName : ''));
	if (hits.length > 1) throw new Error('Mailbox name "' + name + '" exists in several accounts (' + hits.map(h => h.account).join(', ') + '); pass --account');
	return hits[0];
}

function mailboxLabel(mb) {
	let name = '', acc = '';
	try { name = mb.name(); } catch (e) {}
	try { acc = mb.account().name(); } catch (e) {}
	return { name: name, account: acc };
}

// findRuleIndex returns the index of the one rule named `name`. Mail allows
// duplicate rule names; mutations refuse to guess between them.
function findRuleIndex(name) {
	const names = Mail.rules.name();
	const hits = [];
	for (let i = 0; i < names.length; i++) if (names[i] === name) hits.push(i);
	if (hits.length === 0) throw new Error('Rule not found: ' + name);
	if (hits.length > 1) throw new Error(hits.length + ' rules are named "' + name + '"; rename one in Mail first');
	return hits[0];
}
function findRule(name) { return Mail.rules[findRuleIndex(name)]; }

// allRulesInfo reads every rule with one bulk read per property (~0.25 s for
// 18 rules, against ~7 s reading rule by rule).
function allRulesInfo() {
	const R = Mail.rules;
	const names = R.name();
	const n = names.length;
	if (n === 0) return [];
	const g = (f) => { try { return f(); } catch (e) { return null; } };
	const col = {
		enabled: R.enabled(), all: R.allConditionsMustBeMet(), stop: R.stopEvaluatingRules(),
		shouldMove: R.shouldMoveMessage(), shouldCopy: R.shouldCopyMessage(),
		del: R.deleteMessage(), read: R.markRead(), flagged: R.markFlagged(), flagIdx: R.markFlagIndex(),
		color: R.colorMessage(), colorText: R.highlightTextUsingColor(),
		fwd: R.forwardMessage(), redir: R.redirectMessage(), reply: R.replyText(),
		sound: g(() => R.playSound()),
		types: R.ruleConditions.ruleType(), quals: R.ruleConditions.qualifier(),
		exprs: R.ruleConditions.expression(), headers: g(() => R.ruleConditions.header()),
		moveName: g(() => R.moveMessage.name()), moveAcc: g(() => R.moveMessage.account.name()),
		copyName: g(() => R.copyMessage.name()), copyAcc: g(() => R.copyMessage.account.name()),
	};
	const out = [];
	for (let i = 0; i < n; i++) {
		// A rule whose bulk mailbox read failed (e.g. its mailbox is gone)
		// falls back to the per-rule reader.
		if ((col.shouldMove[i] && !col.moveName) || (col.shouldCopy[i] && !col.copyName)) {
			out.push(ruleInfo(R[i], i + 1));
			continue;
		}
		const conditions = [];
		for (let j = 0; j < col.types[i].length; j++) {
			conditions.push({
				index: j + 1, ruleType: String(col.types[i][j]), qualifier: String(col.quals[i][j]),
				expression: col.exprs[i][j] || '', header: (col.headers && col.headers[i] && col.headers[i][j]) || '',
			});
		}
		const a = {};
		if (col.shouldMove[i]) { a.moveToMailbox = col.moveName[i]; a.moveToAccount = col.moveAcc ? col.moveAcc[i] : ''; }
		if (col.shouldCopy[i]) { a.copyToMailbox = col.copyName[i]; a.copyToAccount = col.copyAcc ? col.copyAcc[i] : ''; }
		a.deleteMessage = col.del[i];
		a.markRead = col.read[i];
		a.markFlagged = col.flagged[i] || col.flagIdx[i] >= 0;
		if (col.flagIdx[i] >= 0) a.flagColor = flagColorName(col.flagIdx[i]);
		const color = String(col.color[i]);
		if (color && color !== 'none') { a.color = color; a.colorText = col.colorText[i]; }
		if (col.fwd[i]) a.forwardTo = col.fwd[i];
		if (col.redir[i]) a.redirectTo = col.redir[i];
		if (col.reply[i]) a.replyText = col.reply[i];
		if (col.sound && col.sound[i]) a.playSound = col.sound[i];
		out.push({
			position: i + 1, name: names[i], enabled: col.enabled[i],
			allConditionsMustBeMet: col.all[i], stopEvaluatingRules: col.stop[i],
			conditions: conditions, actions: a,
		});
	}
	return out;
}

function ruleInfo(r, position) {
	const c = r.ruleConditions;
	const types = c.ruleType(), quals = c.qualifier(), exprs = c.expression();
	let headers = [];
	try { headers = c.header(); } catch (e) {}
	const conditions = [];
	for (let i = 0; i < types.length; i++) {
		conditions.push({
			index: i + 1,
			ruleType: String(types[i]),
			qualifier: String(quals[i]),
			expression: exprs[i] || '',
			header: (headers && headers[i]) || '',
		});
	}
	const a = {};
	if (r.shouldMoveMessage()) {
		try { const l = mailboxLabel(r.moveMessage()); a.moveToMailbox = l.name; a.moveToAccount = l.account; } catch (e) { a.moveToMailbox = '(missing mailbox)'; }
	}
	if (r.shouldCopyMessage()) {
		try { const l = mailboxLabel(r.copyMessage()); a.copyToMailbox = l.name; a.copyToAccount = l.account; } catch (e) { a.copyToMailbox = '(missing mailbox)'; }
	}
	a.deleteMessage = r.deleteMessage();
	a.markRead = r.markRead();
	const fi = r.markFlagIndex();
	a.markFlagged = r.markFlagged() || fi >= 0;
	if (fi >= 0) a.flagColor = flagColorName(fi);
	const color = String(r.colorMessage());
	if (color && color !== 'none') { a.color = color; a.colorText = r.highlightTextUsingColor(); }
	const fwd = r.forwardMessage(); if (fwd) a.forwardTo = fwd;
	const red = r.redirectMessage(); if (red) a.redirectTo = red;
	const rep = r.replyText(); if (rep) a.replyText = rep;
	try { const s = r.playSound(); if (s) a.playSound = s; } catch (e) {}
	try { const s = r.runScript(); if (s) a.runScript = String(s); } catch (e) {}
	return {
		position: position,
		name: r.name(),
		enabled: r.enabled(),
		allConditionsMustBeMet: r.allConditionsMustBeMet(),
		stopEvaluatingRules: r.stopEvaluatingRules(),
		conditions: conditions,
		actions: a,
	};
}

// ensureRulesReady refuses edits while Mail is still loading after launch.
// For about two minutes after Mail starts, rule mailboxes don't resolve
// through scripting, and rule edits made then are overwritten when Mail
// finishes loading its rules.
function ensureRulesReady() {
	const R = Mail.rules;
	const movers = R.shouldMoveMessage();
	if (!movers.some(x => x)) return;
	try { R.moveMessage.name(); return; } catch (e) {}
	for (let i = 0; i < movers.length; i++) {
		if (!movers[i]) continue;
		try { R[i].moveMessage().name(); return; } catch (e) {}
	}
	throw new Error('Mail has not finished loading its rules (normal for a couple of minutes after Mail starts; edits made now can be lost). Retry shortly.');
}

// --- address and text matching shared by rule evaluation, stats and audit ---

function addressOf(s) {
	const m = /<([^>]*)>\s*$/.exec(s);
	return (m ? m[1] : s).trim();
}
function nameOf(s) {
	const m = /^(.*)<[^>]*>\s*$/.exec(s);
	return m ? m[1].trim().replace(/^"|"$/g, '') : '';
}

// matchText applies a qualifier to one candidate string (already lower-case).
function matchText(q, text, expr) {
	switch (q) {
	case 'does contain value': return text.indexOf(expr) >= 0;
	case 'does not contain value': return text.indexOf(expr) < 0;
	case 'begins with value': return text.startsWith(expr);
	case 'ends with value': return text.endsWith(expr);
	case 'equal to value': return text === expr;
	default: return null;
	}
}

// matchAddresses tests an address list. For a negative qualifier every
// address must pass; otherwise any one may. Each address is tested as the
// full text, the bare address and the display name, as Mail does.
function matchAddresses(q, list, expr) {
	const neg = q === 'does not contain value';
	if (list.length === 0) return neg;
	for (const raw of list) {
		const full = String(raw || '').toLowerCase();
		const forms = [full, addressOf(full), nameOf(full)].filter(x => x !== '');
		let hit;
		if (neg) hit = forms.every(f => matchText(q, f, expr));
		else hit = forms.some(f => matchText(q, f, expr));
		if (hit === null) return null;
		if (neg && !hit) return false;
		if (!neg && hit) return true;
	}
	return neg;
}

// domainOf returns the lower-case domain of a sender ("Name <a@b.c>" -> "b.c").
function domainOf(sender) {
	const a = addressOf(String(sender || '')).toLowerCase();
	const at = a.lastIndexOf('@');
	return at >= 0 ? a.slice(at + 1) : a;
}

// baseDomainOf keeps the last two labels ("mail.shop.example.com" ->
// "example.com"), or three when the second-to-last is short like co.uk.
function baseDomainOf(domain) {
	const parts = domain.split('.').filter(x => x);
	if (parts.length <= 2) return parts.join('.');
	const n = parts[parts.length - 2].length <= 3 && parts[parts.length - 1].length === 2 ? 3 : 2;
	return parts.slice(-n).join('.');
}

const QUALIFIERS = ['does contain value', 'does not contain value', 'begins with value', 'ends with value', 'equal to value'];
