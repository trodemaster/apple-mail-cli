// Evaluate rules against one mailbox without asking Mail to run them, and
// optionally perform one rule's actions on the matches.
//
// Mail cannot dry-run a rule, so amail evaluates conditions itself: it bulk
// reads only the message fields the conditions need (sender, subject, junk
// status: ~50 µs per message) and matches them in JavaScript, case
// insensitively like Mail. Recipient fields cost ~1 ms per message, so they
// are bulk read only for small mailboxes and otherwise fetched per message up
// to P.recipientLimit. Conditions Mail evaluates from data amail can't cheaply
// see (body, arbitrary headers, contacts, VIP...) are reported as unsupported.

const CHEAP = { 'from header': 'sender', 'subject header': 'subject', 'message is junk mail': 'junk', 'matches every message': 'none' };
const RECIP = { 'to header': ['to'], 'cc header': ['cc'], 'to or cc header': ['to', 'cc'], 'any recipient': ['to', 'cc', 'bcc'] };

function compileRule(info) {
	const conds = [];
	const unsupported = [];
	for (const c of info.conditions) {
		const t = c.ruleType, q = c.qualifier;
		const known = ['does contain value', 'does not contain value', 'begins with value', 'ends with value', 'equal to value'];
		if (t in CHEAP) {
			if ((t === 'from header' || t === 'subject header') && known.indexOf(q) < 0) { unsupported.push(c); continue; }
			conds.push({ c: c, field: CHEAP[t], cheap: true, expr: (c.expression || '').toLowerCase() });
		} else if (t in RECIP) {
			if (known.indexOf(q) < 0) { unsupported.push(c); continue; }
			conds.push({ c: c, field: 'recipients', kinds: RECIP[t], cheap: false, expr: (c.expression || '').toLowerCase() });
		} else {
			unsupported.push(c);
		}
	}
	// Cheap conditions first so recipient reads are skipped where possible.
	conds.sort((a, b) => (a.cheap === b.cheap ? 0 : a.cheap ? -1 : 1));
	return { info: info, conds: conds, unsupported: unsupported, all: info.allConditionsMustBeMet };
}

function main(P) {
	const dl = makeDeadline(P.timeout || 0);
	const target = findMailbox(P.account || '', P.mailbox || 'INBOX');
	const mb = target.mb;

	// Rules: one named rule, or every enabled rule in Mail's order.
	const compiled = [];
	if (P.rule) {
		const i = findRuleIndex(P.rule);
		compiled.push(compileRule(ruleInfo(Mail.rules[i], i + 1)));
	} else {
		for (const info of allRulesInfo()) if (info.enabled) compiled.push(compileRule(info));
	}
	const warnings = [];
	for (const cr of compiled) {
		if (cr.unsupported.length > 0) {
			const what = cr.unsupported.map(c => c.ruleType + ' ' + c.qualifier + ' ' + c.expression).join('; ');
			if (cr.all) warnings.push('Rule "' + cr.info.name + '" requires all conditions and has ones amail cannot evaluate (' + what + '); it is reported as undetermined.');
			else warnings.push('Rule "' + cr.info.name + '": skipped conditions amail cannot evaluate (' + what + '); matches may be undercounted.');
		}
		if (cr.conds.length === 0 && cr.unsupported.length === 0) warnings.push('Rule "' + cr.info.name + '" has no conditions.');
	}

	const msgs = mb.messages;
	const total = msgs.length;
	const scanN = P.maxScan > 0 ? Math.min(total, P.maxScan) : total;
	progress('reading ' + total + ' message ids from ' + target.name);
	const ids = msgs.id();

	const need = {};
	for (const cr of compiled) for (const k of cr.conds) {
		if (k.field === 'recipients') for (const kind of k.kinds) need[kind] = true;
		else need[k.field] = true;
	}
	const cols = {};
	if (need.sender) { progress('reading senders'); cols.sender = msgs.sender(); }
	if (need.subject) { progress('reading subjects'); cols.subject = msgs.subject(); }
	if (need.junk) cols.junk = msgs.junkMailStatus();
	const recipKinds = ['to', 'cc', 'bcc'].filter(k => need[k]);
	const accessor = { to: 'toRecipients', cc: 'ccRecipients', bcc: 'bccRecipients' };
	const bulkRecipients = recipKinds.length > 0 && total <= (P.recipientBulkMax || 3000);
	if (bulkRecipients) {
		for (const k of recipKinds) { progress('reading ' + k + ' recipients'); cols[k] = msgs[accessor[k]].address(); }
	}
	const recipLimit = P.recipientLimit > 0 ? P.recipientLimit : 500;
	let recipFetches = 0;
	const recipCache = {};
	function recipients(i, kinds) {
		if (bulkRecipients) {
			let out = [];
			for (const k of kinds) out = out.concat(cols[k][i] || []);
			return out;
		}
		if (!recipCache[i]) {
			if (recipFetches >= recipLimit || dl.expired()) return null;
			recipFetches++;
			const m = msgs.byId(ids[i]);
			const got = {};
			for (const k of recipKinds) { try { got[k] = m[accessor[k]].address(); } catch (e) { got[k] = []; } }
			recipCache[i] = got;
		}
		let out = [];
		for (const k of kinds) out = out.concat(recipCache[i][k] || []);
		return out;
	}

	function evalCond(k, i) {
		switch (k.field) {
		case 'none': return true;
		case 'junk': return !!cols.junk[i];
		case 'sender': return matchAddresses(k.c.qualifier, [cols.sender[i] || ''], k.expr);
		case 'subject': return matchText(k.c.qualifier, String(cols.subject[i] || '').toLowerCase(), k.expr);
		case 'recipients': {
			const list = recipients(i, k.kinds);
			if (list === null) return null;
			return matchAddresses(k.c.qualifier, list, k.expr);
		}
		}
		return null;
	}
	// Three-valued: true, false, or null when undetermined.
	function evalRule(cr, i) {
		if (cr.conds.length === 0) return cr.unsupported.length > 0 ? null : false;
		let unknown = cr.all && cr.unsupported.length > 0;
		for (const k of cr.conds) {
			const v = evalCond(k, i);
			if (v === null) { unknown = true; continue; }
			if (cr.all && !v) return false;
			if (!cr.all && v) return true;
		}
		if (unknown) return null;
		return cr.all;
	}

	const results = compiled.map(cr => ({ rule: cr.info.name, position: cr.info.position, enabled: cr.info.enabled, matchAll: cr.all, matched: 0, undetermined: 0, ids: [] }));
	let scanned = 0;
	let truncated = false, reason = '';
	for (let i = 0; i < scanN; i++) {
		if (i % 500 === 0 && dl.expired()) { truncated = true; reason = 'time budget reached'; break; }
		for (let j = 0; j < compiled.length; j++) {
			const v = evalRule(compiled[j], i);
			if (v === null) { results[j].undetermined++; continue; }
			if (v) {
				results[j].matched++;
				results[j].ids.push(i);
				if (compiled[j].info.stopEvaluatingRules) break;
			}
		}
		scanned++;
	}
	if (!truncated && scanN < total) { truncated = true; reason = 'scanned the newest ' + scanN + ' of ' + total + ' messages (--max-scan)'; }
	if (!bulkRecipients && recipKinds.length > 0 && recipFetches >= recipLimit) {
		warnings.push('Recipient lookups stopped at ' + recipLimit + ' messages (--recipient-limit); some messages are undetermined.');
	}

	// Details for the first few matches of each rule (one read per field).
	const showLimit = P.showLimit >= 0 ? P.showLimit : 50;
	function describe(i) {
		const d = { id: ids[i] };
		const m = msgs.byId(ids[i]);
		try {
			d.sender = cols.sender ? cols.sender[i] : m.sender();
			d.subject = cols.subject ? cols.subject[i] : m.subject();
			d.dateReceived = m.dateReceived().toISOString();
		} catch (e) {}
		return d;
	}
	for (const r of results) {
		const idx = r.ids;
		r.matches = idx.slice(0, showLimit).map(describe);
		r.matchedIds = idx.map(i => ids[i]);
		delete r.ids;
	}

	const out = {
		account: target.account, mailbox: target.name, total: total, scanned: scanned,
		truncated: truncated, truncatedReason: reason, dryRun: !!P.dryRun,
		rules: results, warnings: warnings,
	};

	if (P.dryRun) return out;
	ensureRulesReady();
	if (compiled.length !== 1) throw new Error('applying actions needs exactly one rule (--rule)');
	if (compiled[0].unsupported.length > 0 && compiled[0].all) {
		throw new Error('Rule "' + compiled[0].info.name + '" has conditions amail cannot evaluate and requires all of them; refusing to act. Use --dry-run to inspect.');
	}

	// Perform the rule's actions on the matches, one message at a time.
	const r = Mail.rules[compiled[0].info.position - 1];
	const A = compiled[0].info.actions;
	const skippedActions = [];
	if (A.forwardTo) skippedActions.push('forward');
	if (A.redirectTo) skippedActions.push('redirect');
	if (A.replyText) skippedActions.push('reply');
	if (A.runScript) skippedActions.push('run script');
	if (A.playSound) skippedActions.push('play sound');
	const moveTo = r.shouldMoveMessage() ? r.moveMessage() : null;
	const copyTo = r.shouldCopyMessage() ? r.copyMessage() : null;
	const flagIdx = A.flagColor ? FLAG_COLORS.indexOf(A.flagColor) : -1;
	if (!moveTo && !copyTo && !A.deleteMessage && !A.markRead && !A.markFlagged && !A.color) {
		throw new Error('Rule "' + compiled[0].info.name + '" has no action amail can perform (' + (skippedActions.join(', ') || 'none') + ')');
	}
	const applied = [];
	const counts = { ok: 0, failed: 0, skipped: 0 };
	const matchedIds = results[0].matchedIds;
	for (let k = 0; k < matchedIds.length; k++) {
		const id = matchedIds[k];
		if (dl.expired()) {
			for (let rest = k; rest < matchedIds.length; rest++) applied.push({ id: matchedIds[rest], status: 'skipped', error: 'time budget reached' });
			counts.skipped += matchedIds.length - k;
			out.truncated = true; out.truncatedReason = 'time budget reached while applying actions';
			break;
		}
		const m = msgs.byId(id);
		try {
			if (A.markRead) m.readStatus = true;
			if (A.markFlagged) { m.flaggedStatus = true; if (flagIdx >= 0) m.flagIndex = flagIdx; }
			if (A.color) m.backgroundColor = A.color;
			if (copyTo) Mail.duplicate(m, { to: copyTo });
			if (A.deleteMessage) m.delete();
			else if (moveTo) Mail.move(m, { to: moveTo });
			applied.push({ id: id, status: 'ok' });
			counts.ok++;
		} catch (e) {
			applied.push({ id: id, status: 'failed', error: String(e) });
			counts.failed++;
		}
		if (k % 50 === 49) progress('applied ' + (k + 1) + '/' + matchedIds.length);
	}
	out.applied = applied;
	out.counts = counts;
	out.skippedActions = skippedActions;
	return out;
}
