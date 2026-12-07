// Rule management. P.op selects the operation; see internal/mail/rules.go.

function sameCondition(a, b) {
	return String(a.ruleType) === String(b.ruleType) &&
		String(a.qualifier) === String(b.qualifier) &&
		String(a.expression || '').toLowerCase() === String(b.expression || '').toLowerCase() &&
		String(a.header || '') === String(b.header || '');
}

function addConditionTo(r, cond) {
	const props = { ruleType: cond.ruleType, expression: cond.expression || '' };
	if (cond.header) props.header = cond.header;
	r.ruleConditions.push(Mail.RuleCondition(props));
	// Set the qualifier after creation, as the AppleScript version did:
	// Mail ignores it in the creation properties for some rule types.
	const n = r.ruleConditions.length;
	r.ruleConditions[n - 1].qualifier = cond.qualifier;
}

function conditionsOf(r) { return ruleInfo(r, 0).conditions; }

// applyActions sets the rule actions present in A. Absent keys are left as
// they are. Forward, redirect, reply and run-script are deliberately not
// settable: amail never configures Mail to send email.
function applyActions(r, A) {
	if ('move' in A) {
		if (A.move) {
			const t = findMailbox(A.moveAccount || '', A.move);
			r.shouldMoveMessage = true;
			r.moveMessage = t.mb;
		} else {
			r.shouldMoveMessage = false;
		}
	}
	if ('copy' in A) {
		if (A.copy) {
			const t = findMailbox(A.copyAccount || '', A.copy);
			r.shouldCopyMessage = true;
			r.copyMessage = t.mb;
		} else {
			r.shouldCopyMessage = false;
		}
	}
	if ('markRead' in A) r.markRead = A.markRead;
	if ('flag' in A) {
		if (A.flag === 'none') {
			r.markFlagged = false;
			r.markFlagIndex = -1;
		} else {
			const idx = FLAG_COLORS.indexOf(A.flag);
			if (idx < 0) throw new Error('unknown flag colour ' + A.flag);
			r.markFlagged = true;
			r.markFlagIndex = idx;
		}
	}
	if ('delete' in A) r.deleteMessage = A.delete;
	if ('color' in A) r.colorMessage = A.color;
	if ('colorText' in A) r.highlightTextUsingColor = A.colorText;
	if ('stop' in A) r.stopEvaluatingRules = A.stop;
}

function hasSendingAction(r) {
	return !!(r.forwardMessage() || r.redirectMessage() || r.replyText());
}

function createRule(name, enabled, all, conditions, actions) {
	if (Mail.rules.name().indexOf(name) >= 0) throw new Error('A rule named "' + name + '" already exists');
	// Validate mailboxes before creating anything.
	if (actions.move) findMailbox(actions.moveAccount || '', actions.move);
	if (actions.copy) findMailbox(actions.copyAccount || '', actions.copy);
	// Build disabled so a half-made rule never acts on arriving mail.
	Mail.rules.push(Mail.Rule({ name: name, enabled: false }));
	const r = findRule(name);
	try {
		expectNoSeedConditions(r);
		r.allConditionsMustBeMet = all;
		for (const c of conditions) addConditionTo(r, c);
		applyActions(r, actions);
		r.enabled = enabled;
	} catch (e) {
		try { r.delete(); } catch (e2) {}
		throw e;
	}
	return ruleInfo(findRule(name), findRuleIndex(name) + 1);
}

// siblingName returns base, base2, base3, ... for n = 1, 2, 3, ...
function siblingName(base, n) { return n === 1 ? base : base + n; }

function addCondition(P) {
	const limit = P.limit > 0 ? P.limit : 80;
	const names = Mail.rules.name();
	if (names.indexOf(P.name) < 0) throw new Error('Rule not found: ' + P.name);
	// Walk the sibling chain (name, name2, name3, ...) to find duplicates and room.
	const chain = [];
	for (let n = 1; ; n++) {
		const sn = siblingName(P.name, n);
		if (names.indexOf(sn) < 0) break;
		chain.push(sn);
	}
	const scan = P.overflow ? chain : [P.name];
	let target = null;
	for (const sn of scan) {
		const r = findRule(sn);
		const conds = conditionsOf(r);
		for (const c of conds) {
			if (sameCondition(c, P.condition)) {
				return { rule: sn, added: false, alreadyPresent: true, createdRule: false, conditionCount: conds.length };
			}
		}
		if (!target && conds.length < limit) target = sn;
	}
	if (!target && !P.overflow) {
		throw new Error('Rule "' + P.name + '" already has ' + limit + ' or more conditions; pass --overflow to use or create a numbered sibling (' + siblingName(P.name, 2) + ')');
	}
	if (target) {
		const r = findRule(target);
		addConditionTo(r, P.condition);
		return { rule: target, added: true, alreadyPresent: false, createdRule: false, conditionCount: r.ruleConditions.length };
	}
	// Every rule in the chain is full: clone the first one's settings.
	const src = findRule(P.name);
	if (hasSendingAction(src)) throw new Error('Rule "' + P.name + '" forwards, redirects or replies; amail will not clone it. Create the sibling in Mail.');
	const newName = siblingName(P.name, chain.length + 1);
	Mail.rules.push(Mail.Rule({ name: newName, enabled: false }));
	const r = findRule(newName);
	try {
		expectNoSeedConditions(r);
		addConditionTo(r, P.condition);
		copySettings(src, r);
	} catch (e) {
		try { r.delete(); } catch (e2) {}
		throw e;
	}
	return { rule: newName, added: true, alreadyPresent: false, createdRule: true, conditionCount: 1 };
}

function removeCondition(P) {
	const r = findRule(P.name);
	const conds = conditionsOf(r);
	let idx = -1;
	if (P.index > 0) {
		if (P.index > conds.length) throw new Error('Rule "' + P.name + '" has ' + conds.length + ' conditions; no condition ' + P.index);
		idx = P.index - 1;
		if (P.match && P.match.expression && !sameCondition(conds[idx], P.match)) {
			throw new Error('Condition ' + P.index + ' is "' + conds[idx].ruleType + ' ' + conds[idx].qualifier + ' ' + conds[idx].expression + '", not what was given; re-run rules show');
		}
	} else {
		const hits = [];
		for (let i = 0; i < conds.length; i++) if (sameCondition(conds[i], P.match)) hits.push(i);
		if (hits.length === 0) throw new Error('No condition in "' + P.name + '" matches ' + P.match.ruleType + ' ' + P.match.qualifier + ' ' + P.match.expression);
		idx = hits[0];
	}
	if (conds.length === 1) throw new Error('Refusing to remove the only condition of "' + P.name + '"; delete the rule instead');
	const oldPosition = findRuleIndex(P.name) + 1;
	const keep = conds.filter((c, i) => i !== idx);
	const rebuilt = rebuildRule(P.name, keep);
	return { rule: P.name, removed: conds[idx], conditionCount: keep.length, oldPosition: oldPosition, newPosition: rebuilt.position };
}

// Deleting a rule condition through scripting (the delete event on a rule
// condition) crashes Mail 16 with a main-thread stack overflow. amail never
// sends it. Removing a condition instead rebuilds the rule: a copy with the
// remaining conditions and the same settings is created, the original is
// deleted and the copy takes its name. Mail appends new rules, so the rebuilt
// rule moves to the end of the rule list.
function rebuildRule(name, conditions) {
	const src = findRule(name);
	refuseUncopyable(src, 'rebuild');
	const names = Mail.rules.name();
	let tmp = name + ' (amail rebuild)';
	for (let n = 2; names.indexOf(tmp) >= 0; n++) tmp = name + ' (amail rebuild ' + n + ')';
	Mail.rules.push(Mail.Rule({ name: tmp, enabled: false }));
	const r = findRule(tmp);
	try {
		expectNoSeedConditions(r);
		for (const c of conditions) addConditionTo(r, c);
		copySettings(src, r);
		if (r.ruleConditions.length !== conditions.length) throw new Error('rebuilt rule has ' + r.ruleConditions.length + ' conditions, expected ' + conditions.length);
	} catch (e) {
		try { r.delete(); } catch (e2) {}
		throw new Error('rebuilding "' + name + '" failed, original left unchanged: ' + e);
	}
	src.delete();
	const i = findRuleIndex(tmp);
	Mail.rules[i].name = name;
	return ruleInfo(Mail.rules[i], i + 1);
}

// New rules have no conditions in Mail 16. amail can't remove one safely
// (see rebuildRule), so a seeded condition aborts the operation.
function expectNoSeedConditions(r) {
	if (r.ruleConditions.length > 0) throw new Error('Mail added default conditions to the new rule; amail cannot remove them safely');
}

// copySettings copies match mode and every action amail manages from src to
// r, then the enabled state last.
function copySettings(src, r) {
	r.allConditionsMustBeMet = src.allConditionsMustBeMet();
	if (src.shouldMoveMessage()) { r.shouldMoveMessage = true; r.moveMessage = src.moveMessage(); }
	if (src.shouldCopyMessage()) { r.shouldCopyMessage = true; r.copyMessage = src.copyMessage(); }
	r.deleteMessage = src.deleteMessage();
	r.markRead = src.markRead();
	r.markFlagged = src.markFlagged();
	r.markFlagIndex = src.markFlagIndex();
	r.colorMessage = src.colorMessage();
	r.highlightTextUsingColor = src.highlightTextUsingColor();
	try { const s = src.playSound(); if (s) r.playSound = s; } catch (e) {}
	r.stopEvaluatingRules = src.stopEvaluatingRules();
	r.enabled = src.enabled();
}

function refuseUncopyable(src, verb) {
	let script = '';
	try { script = src.runScript() ? 'x' : ''; } catch (e) {}
	if (hasSendingAction(src) || script) {
		throw new Error('Rule "' + src.name() + '" forwards, redirects, replies or runs a script; amail will not ' + verb + ' it. Edit it in Mail.');
	}
}

function main(P) {
	if (P.op !== 'list' && P.op !== 'show') ensureRulesReady();
	switch (P.op) {
	case 'list':
		return allRulesInfo();
	case 'show': {
		const i = findRuleIndex(P.name);
		return ruleInfo(Mail.rules[i], i + 1);
	}
	case 'create':
		return createRule(P.name, P.enabled, P.all, P.conditions, P.actions || {});
	case 'delete': {
		const i = findRuleIndex(P.name);
		const info = ruleInfo(Mail.rules[i], i + 1);
		Mail.rules[i].delete();
		return info;
	}
	case 'setEnabled': {
		const r = findRule(P.name);
		r.enabled = P.enabled;
		return ruleInfo(r, findRuleIndex(P.name) + 1);
	}
	case 'rename': {
		if (Mail.rules.name().indexOf(P.newName) >= 0) throw new Error('A rule named "' + P.newName + '" already exists');
		const i = findRuleIndex(P.name);
		Mail.rules[i].name = P.newName;
		return ruleInfo(Mail.rules[i], i + 1);
	}
	case 'setMatch': {
		const r = findRule(P.name);
		r.allConditionsMustBeMet = P.all;
		return ruleInfo(r, findRuleIndex(P.name) + 1);
	}
	case 'setActions': {
		const r = findRule(P.name);
		applyActions(r, P.actions || {});
		return ruleInfo(r, findRuleIndex(P.name) + 1);
	}
	case 'addCondition':
		return addCondition(P);
	case 'removeCondition':
		return removeCondition(P);
	default:
		throw new Error('unknown rules op ' + P.op);
	}
}
