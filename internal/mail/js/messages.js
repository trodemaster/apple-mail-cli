// Message, mailbox and account operations. P.op selects the operation.
//
// Techniques adapted from mail-app-cli (https://github.com/intelligrit/mail-app-cli),
// Copyright (c) 2025 Robert Melton, MIT License; see NOTICE: bulk property
// reads, byId() resolution, the list strategy and global batch mutations.
//
// IDs are Mail's numeric message ids, unique across the whole Mail database,
// so a message is resolved with byId() without enumerating any mailbox.
// Moving a message gives it a new id in the destination.

const SKIP_IN_SEARCH = ['Trash', 'Deleted Messages', 'Junk', 'Spam', 'Sent Messages', 'Sent', 'Drafts',
	'All Mail', '[Gmail]/All Mail', '[Gmail]/Spam', '[Gmail]/Trash', '[Gmail]/Sent Mail', '[Airmail]'];

function iso(d) { try { return d ? d.toISOString() : ''; } catch (e) { return ''; } }

// resolveById returns {msg, mbox} for a numeric id, or null. Commands such as
// move need a specifier scoped to the message's own mailbox, so the message
// is looked up through any container first, then re-resolved in its mailbox.
function resolveById(id) {
	const n = Number(id);
	if (!isFinite(n) || n <= 0 || Math.floor(n) !== n) return null;
	let mbox;
	try { mbox = Mail.inbox().messages.byId(n).mailbox(); mbox.name(); } catch (e) { return null; }
	return { msg: mbox.messages.byId(n), mbox: mbox };
}

// resolveMessage accepts a numeric id, or an RFC Message-ID when a mailbox is
// given (looked up with whose() in that one mailbox only).
function resolveMessage(P) {
	const id = String(P.id || '').trim();
	if (/^\d+$/.test(id)) return resolveById(id);
	if (!P.mailbox) throw new Error('"' + id + '" is not a numeric amail id; pass --mailbox to look up an RFC Message-ID in that mailbox');
	const t = findMailbox(P.account || '', P.mailbox);
	const bare = id.replace(/^</, '').replace(/>$/, '');
	const hits = t.mb.messages.whose({ messageId: bare })();
	if (hits.length === 0) return null;
	const n = hits[0].id();
	return { msg: t.mb.messages.byId(n), mbox: t.mb };
}

function record(m, mbox) {
	const r = {
		id: m.id(),
		messageId: m.messageId() || '',
		subject: m.subject() || '',
		sender: m.sender() || '',
		dateReceived: iso(m.dateReceived()),
		dateSent: iso(m.dateSent()),
		read: m.readStatus(),
		flagged: m.flaggedStatus(),
	};
	const l = mailboxLabel(mbox);
	r.mailbox = l.name;
	r.account = l.account;
	return r;
}

// readBody fetches one message's text. content() can block Mail's whole
// scripting interface while an uncached body downloads, so bodies are only
// ever read one message at a time and never in bulk lists by default.
function readBody(m, wantSource) {
	const b = { content: '', source: '' };
	try { b.content = m.content() || ''; } catch (e) {}
	if (wantSource) {
		try { const s = m.source() || ''; if (s.length <= 8388608) b.source = s; } catch (e) {}
	}
	return b;
}

function parseThreadHeaders(headers) {
	function field(name) {
		const m = headers.match(new RegExp('^' + name + ':([^\\n]*(?:\\n[ \\t]+[^\\n]*)*)', 'im'));
		return m ? m[1].replace(/\s+/g, ' ').trim() : '';
	}
	const inReplyTo = (field('In-Reply-To').match(/<[^>]+>/) || [''])[0];
	const references = field('References').match(/<[^>]+>/g) || [];
	return { inReplyTo: inReplyTo, references: references };
}

function recipients(spec) {
	const out = [];
	let addrs = [], names = [];
	try { addrs = spec.address(); } catch (e) {}
	try { names = spec.name(); } catch (e) {}
	for (let i = 0; i < addrs.length; i++) out.push(names[i] ? names[i] + ' <' + addrs[i] + '>' : addrs[i]);
	return out;
}

function listMessages(P) {
	const t = findMailbox(P.account || '', P.mailbox);
	const M = t.mb.messages;
	const total = M.length;
	let idx = Array.from({ length: total }, (_, i) => i);
	// Filters use one bulk read per property over the whole mailbox.
	if (P.unread) { const rs = M.readStatus(); idx = idx.filter(i => !rs[i]); }
	if (P.flagged) { const fs = M.flaggedStatus(); idx = idx.filter(i => fs[i]); }
	if (P.since || P.before) {
		const dates = M.dateReceived();
		const s = P.since ? new Date(P.since) : null, b = P.before ? new Date(P.before) : null;
		idx = idx.filter(i => { const d = dates[i]; return d && (!s || d >= s) && (!b || d < b); });
	}
	const matched = idx.length;
	const offset = P.offset > 0 ? P.offset : 0;
	idx = P.limit > 0 ? idx.slice(offset, offset + P.limit) : idx.slice(offset);

	// One property read on one message is ~10 ms; a bulk read costs ~75 µs
	// per message (measured on a 45k-message iCloud INBOX). Bulk-read every
	// field when that is cheaper than reading the page message by message,
	// i.e. when total < ~130 x page; otherwise bulk-read only ids and resolve
	// the page with byId. Never index messages with .at(i) in a loop: it
	// re-enumerates the mailbox. Never use AppleScript range specifiers
	// (messages 1 thru N): they cost ~0.1 s per message.
	const PROPS = ['subject', 'sender', 'dateReceived', 'dateSent', 'readStatus', 'flaggedStatus', 'messageId'];
	const ids = M.id();
	const useBulk = total <= Math.max(2000, idx.length * 120);
	const cols = {};
	if (useBulk && idx.length > 0) for (const p of PROPS) cols[p] = M[p]();
	const out = [];
	for (const i of idx) {
		try {
			let r;
			const m = M.byId(ids[i]);
			if (useBulk) {
				r = {
					id: ids[i], messageId: cols.messageId[i] || '', subject: cols.subject[i] || '', sender: cols.sender[i] || '',
					dateReceived: iso(cols.dateReceived[i]), dateSent: iso(cols.dateSent[i]),
					read: cols.readStatus[i], flagged: cols.flaggedStatus[i],
				};
			} else {
				r = {
					id: ids[i], messageId: m.messageId() || '', subject: m.subject() || '', sender: m.sender() || '',
					dateReceived: iso(m.dateReceived()), dateSent: iso(m.dateSent()),
					read: m.readStatus(), flagged: m.flaggedStatus(),
				};
			}
			r.mailbox = t.name;
			r.account = t.account;
			if (P.withBody) { const b = readBody(m, true); r.content = b.content; r._source = b.source; }
			out.push(r);
		} catch (e) { /* message vanished mid-list */ }
	}
	return { account: t.account, mailbox: t.name, total: total, matched: matched, offset: offset, strategy: useBulk ? 'bulk' : 'byId', messages: out };
}

function showMessage(P) {
	const hit = resolveMessage(P);
	if (!hit) throw new Error('Message not found: ' + P.id + ' (ids change when a message is moved)');
	const m = hit.msg;
	const r = record(m, hit.mbox);
	r.to = recipients(m.toRecipients);
	r.cc = recipients(m.ccRecipients);
	r.bcc = recipients(m.bccRecipients);
	try { r.replyTo = m.replyTo() || ''; } catch (e) {}
	try { r.size = m.messageSize(); } catch (e) {}
	try { const fi = m.flagIndex(); if (fi >= 0) r.flagColor = flagColorName(fi); } catch (e) {}
	try { const th = parseThreadHeaders(m.allHeaders() || ''); r.inReplyTo = th.inReplyTo; r.references = th.references; } catch (e) {}
	r.attachments = attachmentList(m);
	if (P.withBody !== false) { const b = readBody(m, !P.mailText); r.content = b.content; r._source = b.source; }
	return r;
}

function attachmentList(m) {
	const out = [];
	const A = m.mailAttachments;
	let names = [];
	try { names = A.name(); } catch (e) { return out; }
	let types = [], sizes = [], dl = [];
	try { types = A.mimeType(); } catch (e) {}
	try { sizes = A.fileSize(); } catch (e) {}
	try { dl = A.downloaded(); } catch (e) {}
	for (let i = 0; i < names.length; i++) {
		out.push({ index: i + 1, name: names[i], mimeType: types[i] || '', size: sizes[i] || 0, downloaded: dl.length ? !!dl[i] : true });
	}
	return out;
}

function saveAttachments(P) {
	const hit = resolveById(P.id);
	if (!hit) throw new Error('Message not found: ' + P.id);
	const A = hit.msg.mailAttachments;
	const list = attachmentList(hit.msg);
	const saved = [];
	for (const want of P.files) {
		const a = list[want.index - 1];
		if (!a) throw new Error('No attachment ' + want.index);
		A[want.index - 1].save({ in: Path(want.path) });
		saved.push({ index: want.index, name: a.name, path: want.path });
	}
	return { id: Number(P.id), saved: saved };
}

// searchMessages scans mailboxes with bulk column reads and matches in
// JavaScript. It is bounded three ways: per-mailbox --max-scan (newest N),
// per-mailbox --limit, and the overall time budget, checked before each
// mailbox's column reads using their estimated cost. Body search reads
// content() one message at a time and is capped by --body-limit.
function searchMessages(P) {
	const dl = makeDeadline(P.timeout || 60);
	const endAt = Date.now() + (P.timeout || 60) * 1000;
	const lc = s => String(s || '').toLowerCase();
	const from = lc(P.from), subject = lc(P.subject), query = lc(P.query);
	const since = P.since ? new Date(P.since) : null, before = P.before ? new Date(P.before) : null;
	const perBox = P.limit > 0 ? P.limit : Infinity;
	const maxScan = P.maxScan > 0 ? P.maxScan : 0;
	const bodyLimit = P.bodyLimit > 0 ? P.bodyLimit : 200;

	// Choose mailboxes.
	const boxes = [];
	const accs = P.account ? [P.account] : accountNames();
	if (P.mailboxes && P.mailboxes.length > 0) {
		for (const name of P.mailboxes) boxes.push(findMailbox(P.account || '', name));
	} else {
		for (const an of accs) {
			const acc = findAccount(an);
			const names = acc.mailboxes.name();
			const order = names.map((n, j) => j).filter(j => SKIP_IN_SEARCH.indexOf(names[j]) < 0);
			order.sort((a, b) => (names[b] === 'INBOX') - (names[a] === 'INBOX'));
			for (const j of order) boxes.push({ account: an, name: names[j], mb: acc.mailboxes.at(j) });
		}
	}

	const results = [], scanned = [], warnings = [], reasons = [];
	let truncated = false;
	for (const box of boxes) {
		const info = { account: box.account, mailbox: box.name, total: 0, scanned: 0, matched: 0 };
		scanned.push(info);
		if (dl.expired()) { info.skipped = 'time budget reached'; truncated = true; continue; }
		const M = box.mb.messages;
		let total;
		try { total = M.length; } catch (e) { info.skipped = String(e); continue; }
		info.total = total;
		if (total === 0) continue;
		const cols = ['id'];
		// --ids-only builds rows from columns alone, so it always reads them.
		if (from || query || P.idsOnly) cols.push('sender');
		if (subject || query || P.idsOnly) cols.push('subject');
		if (since || before || P.idsOnly) cols.push('dateReceived');
		if (P.unread) cols.push('readStatus');
		if (P.notFlagged) cols.push('flaggedStatus');
		if (P.notReplied) cols.push('wasRepliedTo');
		// Bulk reads cost ~0.1 ms per message per column; skip a mailbox the
		// remaining budget can't cover rather than overrun.
		const estimate = total * cols.length * 0.1;
		if (Date.now() + estimate > endAt) {
			info.skipped = 'not enough time budget left (~' + Math.round(estimate / 1000) + ' s needed)';
			truncated = true;
			continue;
		}
		if (query && total > 5000) warnings.push('Body search in ' + box.name + ' (' + total + ' messages) only reads the newest ' + bodyLimit + ' bodies (--body-limit).');
		progress('searching ' + box.account + '/' + box.name + ' (' + total + ')');
		const C = {};
		try { for (const c of cols) C[c] = M[c](); } catch (e) { info.skipped = String(e); continue; }
		const n = maxScan > 0 ? Math.min(total, maxScan) : total;
		if (n < total) { truncated = true; reasons.push(box.name + ': scanned newest ' + n + ' of ' + total + ' (--max-scan)'); }
		let bodiesRead = 0;
		for (let i = 0; i < n; i++) {
			if (i % 1000 === 0 && dl.expired()) { truncated = true; info.stopped = 'time budget reached'; break; }
			if (info.matched >= perBox) { if (i < n) info.limited = true; break; }
			info.scanned = i + 1;
			if (since || before) { const d = C.dateReceived[i]; if (!d || (since && d < since) || (before && d >= before)) continue; }
			if (P.unread && C.readStatus[i]) continue;
			if (P.notFlagged && C.flaggedStatus[i]) continue;
			if (P.notReplied && C.wasRepliedTo[i]) continue;
			if (from && lc(C.sender[i]).indexOf(from) < 0) continue;
			if (subject && lc(C.subject[i]).indexOf(subject) < 0) continue;
			let how = 'fields';
			if (query && lc(C.subject[i]).indexOf(query) < 0 && lc(C.sender[i]).indexOf(query) < 0) {
				if (!P.body) continue;
				if (bodiesRead >= bodyLimit) { info.bodyLimitReached = true; continue; }
				bodiesRead++;
				let text = '';
				try { text = M.byId(C.id[i]).content() || ''; } catch (e) {}
				if (lc(text).indexOf(query) < 0) continue;
				how = 'body';
			}
			let r;
			if (P.idsOnly) {
				r = { id: C.id[i], sender: C.sender[i] || '', subject: C.subject[i] || '', dateReceived: iso(C.dateReceived[i]), mailbox: box.name, account: box.account, matchedIn: how };
				info.matched++;
				results.push(r);
				emit(r);
				continue;
			}
			const m = M.byId(C.id[i]);
			try {
				r = {
					id: C.id[i], messageId: m.messageId() || '', subject: m.subject() || '', sender: m.sender() || '',
					dateReceived: iso(m.dateReceived()), read: m.readStatus(), flagged: m.flaggedStatus(),
					mailbox: box.name, account: box.account, matchedIn: how,
				};
			} catch (e) { continue; }
			info.matched++;
			results.push(r);
			emit(r);
		}
		if (info.limited) { truncated = true; reasons.push(box.name + ': stopped at --limit ' + perBox + '; more may match'); }
		if (results.length > 50000) { truncated = true; reasons.push('stopped after 50000 results'); break; }
		if (info.bodyLimitReached) { truncated = true; reasons.push(box.name + ': body search stopped after ' + bodyLimit + ' bodies (--body-limit)'); }
		if (info.stopped) reasons.push(box.name + ': ' + info.stopped);
	}
	if (scanned.some(s => s.skipped && s.skipped.indexOf('time') >= 0)) reasons.push('some mailboxes were skipped: time budget');
	return { results: results, mailboxes: scanned, truncated: truncated, truncatedReasons: reasons, warnings: warnings };
}

// mutate applies one action to messages identified only by id. Each message's
// own mailbox and account supply the context, so ids from different
// mailboxes and accounts mix freely in one call.
// Mailbox names that are an account's trash. Deleting a message from one of
// them removes it permanently, so delete skips them.
const TRASH_NAMES = ['trash', 'deleted messages', 'deleted items', 'bin', '[gmail]/trash'];

function mutate(P) {
	const results = [];
	const trashSafe = {};
	const archiveBoxes = {};
	const flagIdx = P.color ? FLAG_COLORS.indexOf(P.color) : -1;
	const destCache = {};
	for (const id of Array.from(new Set(P.ids.map(String)))) {
		const r = { id: Number(id), status: 'ok' };
		const hit = resolveById(id);
		if (!hit) { r.status = 'missing'; r.error = 'not found (ids change when a message is moved)'; results.push(r); continue; }
		const msg = hit.msg;
		try {
			const l = mailboxLabel(hit.mbox);
			r.account = l.account; r.mailbox = l.name;
			try { r.subject = msg.subject(); } catch (e) {}
			const acc = hit.mbox.account();
			let dest = null;
			if (P.action === 'move') {
				const key = (P.targetAccount || l.account) + '\u0000' + P.target;
				if (!(key in destCache)) {
					try { destCache[key] = findMailbox(P.targetAccount || l.account, P.target); } catch (e) { destCache[key] = null; }
				}
				dest = destCache[key];
				if (!dest) throw new Error('mailbox "' + P.target + '" not found in ' + (P.targetAccount || l.account));
				if (dest.name === l.name && dest.account === l.account) { r.status = 'skipped'; r.error = 'already in ' + l.name; results.push(r); continue; }
				r.to = dest.name;
			} else if (P.action === 'archive') {
				if (!(l.account in archiveBoxes)) {
					try { archiveBoxes[l.account] = findMailbox(l.account, 'Archive'); } catch (e) { archiveBoxes[l.account] = null; }
				}
				dest = archiveBoxes[l.account];
				if (!dest) throw new Error('no mailbox named Archive in ' + l.account);
				if (l.name === 'Archive') { r.status = 'skipped'; r.error = 'already archived'; results.push(r); continue; }
				r.to = 'Archive';
			} else if (P.action === 'delete') {
				if (TRASH_NAMES.indexOf(l.name.toLowerCase()) >= 0) { r.status = 'skipped'; r.error = 'already in ' + l.name + '; deleting again would remove it permanently'; results.push(r); continue; }
				if (!(l.account in trashSafe)) {
					try { trashSafe[l.account] = acc.moveDeletedMessagesToTrash(); } catch (e) { trashSafe[l.account] = false; }
				}
				if (!trashSafe[l.account]) throw new Error('account ' + l.account + ' deletes permanently ("Move deleted messages to Trash" is off); refusing');
				r.to = 'Trash';
			}
			if (!P.dryRun) {
				switch (P.action) {
				case 'read': msg.readStatus = true; break;
				case 'unread': msg.readStatus = false; break;
				case 'flag': msg.flaggedStatus = true; if (flagIdx >= 0) msg.flagIndex = flagIdx; break;
				case 'unflag': msg.flaggedStatus = false; break;
				case 'delete': msg.delete(); break;
				case 'move': case 'archive': Mail.move(msg, { to: dest.mb }); break;
				default: throw new Error('unknown action ' + P.action);
				}
			}
		} catch (e) {
			r.status = 'failed'; r.error = String((e && e.message) || e);
		}
		results.push(r);
	}
	const s = { action: P.action, dryRun: !!P.dryRun, results: results, ok: 0, missing: 0, failed: 0, skipped: 0 };
	for (const r of results) s[r.status]++;
	return s;
}

function markMailbox(mb, read, dryRun) {
	if (read) { try { if (mb.unreadCount() === 0) return 0; } catch (e) {} }
	// Bulk assignment on a whose() result isn't supported; loop over it.
	const pending = mb.messages.whose({ readStatus: !read })();
	if (!dryRun) for (let i = 0; i < pending.length; i++) pending[i].readStatus = read;
	return pending.length;
}

function markRead(P) {
	const out = [];
	const handle = (accName, mb) => {
		const r = { account: accName, mailbox: '', changed: 0 };
		try { r.mailbox = mb.name(); r.changed = markMailbox(mb, !P.unread, P.dryRun); } catch (e) { r.error = String(e); }
		out.push(r);
	};
	const wanted = an => !P.account || P.account === an;
	if (P.mailbox) {
		const t = findMailbox(P.account || '', P.mailbox);
		handle(t.account, t.mb);
	}
	for (const kind of P.kinds || []) {
		if (kind === 'trash' || kind === 'junk') {
			const subs = Mail[kind + 'Mailbox']().mailboxes();
			for (let i = 0; i < subs.length; i++) {
				let an = '';
				try { an = subs[i].account().name(); } catch (e) { continue; }
				if (wanted(an)) handle(an, subs[i]);
			}
		} else if (kind === 'archive') {
			for (const an of accountNames()) {
				if (!wanted(an)) continue;
				let t = null;
				try { t = findMailbox(an, 'Archive'); } catch (e) {}
				if (t) handle(an, t.mb);
			}
		} else {
			throw new Error('unknown mailbox kind ' + kind);
		}
	}
	return { dryRun: !!P.dryRun, read: !P.unread, mailboxes: out };
}

function listMailboxes(P) {
	const out = [];
	for (const an of (P.account ? [P.account] : accountNames())) {
		const acc = findAccount(an);
		const names = acc.mailboxes.name();
		const unread = acc.mailboxes.unreadCount();
		for (let j = 0; j < names.length; j++) {
			const r = { name: names[j], account: an, unreadCount: unread[j] };
			if (P.counts) { try { r.totalCount = acc.mailboxes.at(j).messages.length; } catch (e) { r.totalCount = -1; } }
			out.push(r);
		}
	}
	return out;
}

function listAccounts() {
	const A = Mail.accounts;
	const names = A.name();
	const out = [];
	for (let i = 0; i < names.length; i++) {
		const acc = A.byName(names[i]);
		const r = { name: names[i] };
		try { r.id = acc.id(); } catch (e) {}
		try { r.emailAddresses = acc.emailAddresses() || []; } catch (e) { r.emailAddresses = []; }
		try { r.fullName = acc.fullName() || ''; } catch (e) {}
		try { r.type = String(acc.accountType()); } catch (e) {}
		try { r.enabled = acc.enabled(); } catch (e) {}
		out.push(r);
	}
	return out;
}

function main(P) {
	switch (P.op) {
	case 'health': {
		const t = Date.now();
		const n = Mail.accounts.length;
		return { accounts: n, ms: Date.now() - t };
	}
	case 'accounts': return listAccounts();
	case 'mailboxes': return listMailboxes(P);
	case 'list': return listMessages(P);
	case 'show': return showMessage(P);
	case 'search': return searchMessages(P);
	case 'mutate': return mutate(P);
	case 'markRead': return markRead(P);
	case 'attachments': {
		const hit = resolveById(P.id);
		if (!hit) throw new Error('Message not found: ' + P.id);
		return { id: Number(P.id), subject: hit.msg.subject(), attachments: attachmentList(hit.msg) };
	}
	case 'saveAttachments': return saveAttachments(P);
	case 'sync': {
		if (P.account) Mail.checkForNewMail({ for: findAccount(P.account) });
		else Mail.checkForNewMail();
		return { checked: P.account || 'all accounts' };
	}
	case 'openId': {
		const hit = resolveById(P.id);
		if (!hit) throw new Error('Message not found: ' + P.id);
		return { messageId: hit.msg.messageId() };
	}
	default: throw new Error('unknown op ' + P.op);
	}
}
