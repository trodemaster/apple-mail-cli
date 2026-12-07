// Read-only analysis for cleanup and rule design: who sends the mail
// (stats senders) and how well the rules fit it (rules audit). Both bulk-read
// columns per mailbox (~0.1 ms per message per column) under a time budget
// and skip, with a reason, any mailbox the remaining budget can't cover.

const ANALYSIS_SKIP = ['Trash', 'Deleted Messages', 'Junk', 'Spam', 'Sent Messages', 'Sent', 'Drafts',
	'All Mail', '[Gmail]/All Mail', '[Gmail]/Spam', '[Gmail]/Trash', '[Gmail]/Sent Mail', '[Airmail]'];

function isoOf(d) { try { return d ? d.toISOString() : ''; } catch (e) { return ''; } }

// pickMailboxes resolves named mailboxes, or every mailbox minus the skip list.
function pickMailboxes(account, names) {
	if (names && names.length > 0) return names.map(n => findMailbox(account || '', n));
	const out = [];
	for (const an of (account ? [account] : accountNames())) {
		const acc = findAccount(an);
		const all = acc.mailboxes.name();
		for (let j = 0; j < all.length; j++) {
			if (ANALYSIS_SKIP.indexOf(all[j]) < 0) out.push({ account: an, name: all[j], mb: acc.mailboxes.at(j) });
		}
	}
	return out;
}

// readColumns bulk-reads cols from a mailbox if the budget allows.
// Returns {total, C} or {total, skipped}.
function readColumns(box, cols, endAt) {
	const M = box.mb.messages;
	const total = M.length;
	if (total === 0) return { total: 0, C: {} };
	const est = total * cols.length * 0.1;
	if (Date.now() + est > endAt) return { total: total, skipped: 'not enough time budget left (~' + Math.round(est / 1000) + ' s needed)' };
	progress('reading ' + box.account + '/' + box.name + ' (' + total + ')');
	const C = {};
	for (const c of cols) C[c] = M[c]();
	return { total: total, C: C };
}

function fromConditions(rules) {
	const out = [];
	for (const r of rules) {
		for (const c of r.conditions) {
			if (c.ruleType === 'from header' && c.qualifier !== 'does not contain value' && QUALIFIERS.indexOf(c.qualifier) >= 0) {
				out.push({ rule: r, c: c, expr: (c.expression || '').toLowerCase() });
			}
		}
	}
	return out;
}

function senderStats(P) {
	const endAt = Date.now() + (P.timeout || 120) * 1000;
	const by = P.by || 'domain';
	const since = P.since ? new Date(P.since) : null, before = P.before ? new Date(P.before) : null;
	const groups = {};
	const boxes = [];
	let truncated = false;
	for (const box of pickMailboxes(P.account, P.mailboxes)) {
		const info = { account: box.account, mailbox: box.name, total: 0, counted: 0 };
		boxes.push(info);
		let res;
		try { res = readColumns(box, ['sender', 'dateReceived', 'readStatus', 'flaggedStatus', 'wasRepliedTo'], endAt); } catch (e) { info.skipped = String(e); continue; }
		info.total = res.total;
		if (res.skipped) { info.skipped = res.skipped; truncated = true; continue; }
		const C = res.C;
		for (let i = 0; i < res.total; i++) {
			const d = C.dateReceived[i];
			if ((since && (!d || d < since)) || (before && (!d || d >= before))) continue;
			const s = C.sender[i] || '';
			const dom = domainOf(s);
			const key = by === 'address' ? addressOf(s).toLowerCase() : by === 'base' ? baseDomainOf(dom) : dom;
			let g = groups[key];
			if (!g) g = groups[key] = { key: key, count: 0, unread: 0, flagged: 0, replied: 0, first: null, last: null, lastSender: '', mailboxes: {}, names: {} };
			g.count++;
			if (!C.readStatus[i]) g.unread++;
			if (C.flaggedStatus[i]) g.flagged++;
			if (C.wasRepliedTo[i]) g.replied++;
			if (d && (!g.first || d < g.first)) g.first = d;
			if (d && (!g.last || d > g.last)) { g.last = d; g.lastSender = s; }
			g.mailboxes[box.name] = (g.mailboxes[box.name] || 0) + 1;
			const nm = nameOf(s) || addressOf(s);
			g.names[nm] = (g.names[nm] || 0) + 1;
			info.counted++;
		}
	}
	let list = Object.keys(groups).map(k => groups[k]);
	const sorters = {
		count: (a, b) => b.count - a.count,
		unread: (a, b) => b.unread - a.unread || b.count - a.count,
		stale: (a, b) => (a.last || 0) - (b.last || 0) || b.count - a.count,
	};
	list.sort(sorters[P.sort] || sorters.count);
	const totalGroups = list.length;
	if (P.top > 0) list = list.slice(0, P.top);

	// Which rules would file each group's most recent sender.
	const rules = allRulesInfo();
	const conds = fromConditions(rules);
	const out = list.map(g => {
		const covered = [];
		const s = String(g.lastSender || '').toLowerCase();
		for (const k of conds) {
			if (covered.some(x => x.rule === k.rule.name)) continue;
			if (matchAddresses(k.c.qualifier, [s], k.expr)) {
				covered.push({ rule: k.rule.name, enabled: k.rule.enabled, moveTo: k.rule.actions.moveToMailbox || '', condition: k.c.index });
			}
		}
		const names = Object.keys(g.names).sort((a, b) => g.names[b] - g.names[a]).slice(0, 3);
		return {
			key: g.key, count: g.count, unread: g.unread, flagged: g.flagged, replied: g.replied,
			firstDate: isoOf(g.first), lastDate: isoOf(g.last), names: names,
			mailboxes: g.mailboxes, rules: covered,
		};
	});
	return { by: by, groups: out, totalGroups: totalGroups, mailboxes: boxes, truncated: truncated };
}

// --- rules audit ---

function normCond(c) {
	return [c.ruleType, c.qualifier, String(c.expression || '').trim().toLowerCase(), c.header || ''].join('\u0000');
}

// subsumes reports whether condition a matches everything b matches (same
// type), for the qualifiers where that is easy to know.
function subsumes(a, b) {
	if (a.ruleType !== b.ruleType) return false;
	const ea = String(a.expression || '').toLowerCase(), eb = String(b.expression || '').toLowerCase();
	if (!ea || !eb || ea === eb && a.qualifier === b.qualifier) return false;
	if (a.qualifier === 'does contain value' && ['does contain value', 'begins with value', 'ends with value', 'equal to value'].indexOf(b.qualifier) >= 0) return eb.indexOf(ea) >= 0;
	// Mail compares plain strings: "ends with ample.com" also catches
	// example.com, so this is exact, not label-aware.
	if (a.qualifier === 'ends with value' && (b.qualifier === 'ends with value' || b.qualifier === 'equal to value')) return eb.endsWith(ea);
	if (a.qualifier === 'begins with value' && (b.qualifier === 'begins with value' || b.qualifier === 'equal to value')) return eb.startsWith(ea);
	return false;
}

function rulesAudit(P) {
	const endAt = Date.now() + (P.timeout || 180) * 1000;
	const limit = P.maxConditions > 0 ? P.maxConditions : 80;
	const rules = allRulesInfo();
	const findings = [];
	const add = (severity, rule, kind, message, extra) => findings.push(Object.assign({ severity: severity, rule: rule, kind: kind, message: message }, extra || {}));

	// Static checks.
	const seen = {};
	for (const r of rules) {
		const dest = r.actions.moveToMailbox || '';
		if (!r.enabled) add('info', r.name, 'disabled', 'rule is disabled');
		if (r.conditions.length === 0) add('warning', r.name, 'noConditions', 'rule has no conditions');
		if (r.conditions.length > limit) add('warning', r.name, 'tooManyConditions', r.conditions.length + ' conditions (convention: at most ' + limit + ')');
		if (dest === '(missing mailbox)') add('error', r.name, 'missingMailbox', 'move destination no longer resolves');
		if (r.actions.forwardTo || r.actions.redirectTo || r.actions.replyText) add('warning', r.name, 'sendsMail', 'rule forwards, redirects or replies');
		const within = {};
		for (const c of r.conditions) {
			const e = String(c.expression || '');
			if (e !== e.trim()) add('warning', r.name, 'whitespace', 'condition ' + c.index + ' has leading/trailing spaces: "' + e + '"', { condition: c.index });
			if (c.qualifier !== 'none' && !e.trim() && c.ruleType !== 'matches every message') add('warning', r.name, 'emptyExpression', 'condition ' + c.index + ' has an empty expression', { condition: c.index });
			if (c.ruleType === 'from header' && c.qualifier === 'ends with value' && e.trim() && !/[.@]/.test(e)) add('warning', r.name, 'broad', 'condition ' + c.index + ' "ends with ' + e + '" has no dot or @ and may match far more than intended', { condition: c.index });
			const k = normCond(c);
			if (within[k]) add('warning', r.name, 'duplicate', 'condition ' + c.index + ' duplicates condition ' + within[k], { condition: c.index });
			else within[k] = c.index;
			(seen[k] = seen[k] || []).push({ rule: r, c: c });
		}
	}
	for (const k of Object.keys(seen)) {
		const hits = seen[k];
		const ruleNames = Array.from(new Set(hits.map(h => h.rule.name)));
		if (ruleNames.length < 2) continue;
		const dests = Array.from(new Set(hits.map(h => h.rule.actions.moveToMailbox || '')));
		const c = hits[0].c;
		const what = c.ruleType + ' ' + c.qualifier + ' "' + c.expression + '"';
		if (dests.length > 1) add('error', ruleNames.join(', '), 'conflict', what + ' is in rules with different destinations (' + dests.join(', ') + '); which one wins depends on rule order and "stop evaluating rules"');
		else add('warning', ruleNames.join(', '), 'crossDuplicate', what + ' appears in ' + ruleNames.length + ' rules');
	}
	// Overlap: a broader condition makes a narrower one redundant (same
	// destination) or shadows it (different destination).
	const all = [];
	for (const r of rules) for (const c of r.conditions) if (c.ruleType === 'from header' || c.ruleType === 'subject header') all.push({ r: r, c: c });
	for (const a of all) {
		for (const b of all) {
			if (a === b || !subsumes(a.c, b.c)) continue;
			const da = a.r.actions.moveToMailbox || '', db = b.r.actions.moveToMailbox || '';
			const msg = b.r.name + ' #' + b.c.index + ' "' + b.c.expression + '" is already matched by ' + a.r.name + ' #' + a.c.index + ' (' + a.c.qualifier + ' "' + a.c.expression + '")';
			if (da === db) add('info', b.r.name, 'redundant', msg + '; same destination, so it can go', { condition: b.c.index });
			else add('warning', b.r.name, 'overlap', msg + ' which files to ' + (da || '(no move)') + ' instead of ' + (db || '(no move)'), { condition: b.c.index });
		}
	}

	// Usage: how many messages each condition matches in the source mailbox
	// (still waiting to be filed) and in the rule's destination.
	let truncated = false;
	const colsCache = {};
	const skipped = [];
	function columns(account, name) {
		const key = account + '\u0000' + name;
		if (key in colsCache) return colsCache[key];
		let res = null;
		try {
			const box = findMailbox(account, name);
			res = readColumns(box, ['sender', 'subject', 'dateReceived'], endAt);
			if (res.skipped) { skipped.push({ mailbox: name, reason: res.skipped }); truncated = true; res = null; }
		} catch (e) { skipped.push({ mailbox: name, reason: String(e) }); }
		colsCache[key] = res;
		return res;
	}
	function usage(res, c) {
		if (!res) return null;
		const field = c.ruleType === 'from header' ? 'sender' : c.ruleType === 'subject header' ? 'subject' : null;
		if (!field || QUALIFIERS.indexOf(c.qualifier) < 0) return null;
		const expr = String(c.expression || '').toLowerCase();
		let n = 0, last = null;
		for (let i = 0; i < res.total; i++) {
			const v = String(res.C[field][i] || '').toLowerCase();
			const hit = field === 'sender' ? matchAddresses(c.qualifier, [v], expr) : matchText(c.qualifier, v, expr);
			if (hit) { n++; const d = res.C.dateReceived[i]; if (d && (!last || d > last)) last = d; }
		}
		return { count: n, last: isoOf(last) };
	}
	const out = [];
	const source = P.source || 'INBOX';
	for (const r of rules) {
		const rr = { name: r.name, position: r.position, enabled: r.enabled, matchAll: r.allConditionsMustBeMet, moveTo: r.actions.moveToMailbox || '', conditionCount: r.conditions.length };
		if (P.usage) {
			const acct = r.actions.moveToAccount || P.account || '';
			const src = columns(P.account || acct, source);
			const dst = rr.moveTo && rr.moveTo !== '(missing mailbox)' ? columns(acct, rr.moveTo) : null;
			rr.conditions = r.conditions.map(c => {
				const s = usage(src, c), d = usage(dst, c);
				const row = { index: c.index, ruleType: c.ruleType, qualifier: c.qualifier, expression: c.expression };
				if (s) row.inSource = s.count;
				if (d) { row.inDestination = d.count; row.lastSeen = d.last; }
				if (!s && !d) row.unevaluated = true;
				if (s && d && s.count === 0 && d.count === 0) add('info', r.name, 'unused', 'condition ' + c.index + ' "' + c.expression + '" matches nothing in ' + source + ' or ' + rr.moveTo, { condition: c.index });
				if (s && s.count > 0 && r.enabled) add('info', r.name, 'unfiled', s.count + ' message(s) in ' + source + ' match condition ' + c.index + ' "' + c.expression + '" (apply the rule to file them)', { condition: c.index });
				return row;
			});
		}
		out.push(rr);
	}
	const order = { error: 0, warning: 1, info: 2 };
	findings.sort((a, b) => order[a.severity] - order[b.severity]);
	const counts = { error: 0, warning: 0, info: 0 };
	for (const f of findings) counts[f.severity]++;
	return { rules: out, findings: findings, counts: counts, source: source, truncated: truncated, skippedMailboxes: skipped };
}

function main(P) {
	switch (P.op) {
	case 'senders': return senderStats(P);
	case 'audit': return rulesAudit(P);
	default: throw new Error('unknown op ' + P.op);
	}
}
