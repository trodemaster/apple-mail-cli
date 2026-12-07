package mail

import (
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

func ptr[T any](v T) *T { return &v }

func TestConditionResolve(t *testing.T) {
	c, err := ConditionSpec{Type: "from", Qualifier: "ends-with", Expression: "example.com"}.resolve()
	if err != nil || c.RuleType != "from header" || c.Qualifier != "ends with value" {
		t.Fatalf("got %+v, %v", c, err)
	}
	if c, err := (ConditionSpec{Type: "every"}).resolve(); err != nil || c.Qualifier != "none" {
		t.Fatalf("every: %+v, %v", c, err)
	}
	for _, bad := range []ConditionSpec{
		{Type: "nope", Qualifier: "contains", Expression: "x"},
		{Type: "from", Qualifier: "nope", Expression: "x"},
		{Type: "from", Qualifier: "contains"},
		{Type: "header", Qualifier: "contains", Expression: "x"},
	} {
		if _, err := bad.resolve(); err == nil {
			t.Errorf("%+v: want error", bad)
		}
	}
	// Mail's own names pass through.
	if c, err := (ConditionSpec{Type: "subject header", Qualifier: "does contain value", Expression: "x"}).resolve(); err != nil || c.RuleType != "subject header" {
		t.Fatalf("passthrough: %+v, %v", c, err)
	}
}

func TestActionChanges(t *testing.T) {
	if !(ActionChanges{}).Empty() {
		t.Error("zero value should be empty")
	}
	if err := (ActionChanges{Flag: ptr("teal")}).Validate(); err == nil {
		t.Error("bad flag colour accepted")
	}
	if err := (ActionChanges{Color: ptr("other")}).Validate(); err == nil {
		t.Error("bad message colour accepted")
	}
	if err := (ActionChanges{Delete: ptr(true), Move: ptr("X")}).Validate(); err == nil {
		t.Error("delete+move accepted")
	}
	if err := (ActionChanges{Delete: ptr(true), Move: ptr("")}).Validate(); err != nil {
		t.Errorf("delete with move removal rejected: %v", err)
	}
	if (ActionChanges{Stop: ptr(true)}).PerformsSomething() {
		t.Error("stop alone does nothing to a message")
	}
	if !(ActionChanges{Flag: ptr("red")}).PerformsSomething() {
		t.Error("flag is an action")
	}
	if (ActionChanges{Flag: ptr("none"), Move: ptr("")}).PerformsSomething() {
		t.Error("removals are not actions")
	}
}

func TestQuoteAppleScript(t *testing.T) {
	got := QuoteAppleScript(`a "b" \c`)
	if got != `"a \"b\" \\c"` {
		t.Fatalf("got %s", got)
	}
}

// withStub runs body inside a function scope whose own Application() shadows
// the real one, so scripts load without contacting Mail. body must return.
func withStub(body string) string {
	return "(function() {\nfunction Application(name) { return {}; }\n" + body + "\n})()"
}

func runJXATest(t *testing.T, script string) string {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("JXA requires macOS")
	}
	out, err := exec.Command("osascript", "-l", "JavaScript", "-e", script).CombinedOutput()
	if err != nil {
		t.Fatalf("osascript: %v: %s", err, out)
	}
	return strings.TrimSpace(string(out))
}

// Every embedded script must at least parse. Wrapping it in a function that
// is never called checks syntax without running anything.
func TestJXAScriptsParse(t *testing.T) {
	for name, s := range map[string]string{"rules": rulesJS, "rules_eval": rulesEvalJS, "messages": messagesJS, "analysis": analysisJS} {
		t.Run(name, func(t *testing.T) {
			runJXATest(t, "function __unused() {\n"+jsLib+"\n"+s+"\n"+jsRunHandler+"\n}\n'ok'")
		})
	}
}

func TestRuleMatching(t *testing.T) {
	checks := `
function check(v, msg) { if (!v) throw new Error(msg); }
const E = 'ends with value', C = 'does contain value', N = 'does not contain value', Q = 'equal to value', B = 'begins with value';
check(matchAddresses(E, ['Shop <news@shop.example.com>'], 'example.com'), 'ends-with on address');
check(!matchAddresses(E, ['Shop <news@shop.example.org>'], 'example.com'), 'ends-with miss');
check(matchAddresses(Q, ['Ann <ann@x.org>'], 'ann@x.org'), 'equals bare address');
check(matchAddresses(Q, ['ann@x.org'], 'ann@x.org'), 'equals without display name');
check(matchAddresses(B, ['ann <ann@x.org>'], 'ann@'), 'begins-with address');
check(matchAddresses(C, ['"big shop" <a@b.c>'], 'big shop'), 'contains name');
check(matchAddresses(N, ['a@b.c', 'd@e.f'], 'zzz'), 'not-contains all');
check(!matchAddresses(N, ['a@b.c', 'zzz@e.f'], 'zzz'), 'not-contains one hit');
check(matchAddresses(N, [], 'zzz'), 'not-contains empty list');
check(!matchAddresses(C, [], 'zzz'), 'contains empty list');
check(matchText(C, 'your receipt #12', 'receipt'), 'subject contains');
check(matchText('less than value', 'x', 'y') === null, 'unsupported qualifier');
const r = compileRule({ name: 'r', allConditionsMustBeMet: false, conditions: [
	{ ruleType: 'to header', qualifier: C, expression: 'X' },
	{ ruleType: 'from header', qualifier: E, expression: 'A.COM' },
	{ ruleType: 'message content', qualifier: C, expression: 'body' },
] });
check(r.conds.length === 2 && r.conds[0].field === 'sender' && r.conds[0].expr === 'a.com', 'cheap first, lower-cased');
check(r.unsupported.length === 1, 'body unsupported');
return 'passed';
`
	got := runJXATest(t, withStub(jsLib+"\n"+rulesEvalJS+"\n"+checks))
	if got != "passed" {
		t.Fatalf("got %q", got)
	}
}

func TestThreadHeaders(t *testing.T) {
	checks := `
const h = 'Subject: x\nIn-Reply-To: <a@b>\nReferences: <1@x>\n <2@x>\nTo: y\n';
const r = parseThreadHeaders(h);
if (r.inReplyTo !== '<a@b>' || r.references.length !== 2) throw new Error(JSON.stringify(r));
return 'passed';
`
	if got := runJXATest(t, withStub(jsLib+"\n"+messagesJS+"\n"+checks)); got != "passed" {
		t.Fatalf("got %q", got)
	}
}

func TestAnalysisHelpers(t *testing.T) {
	checks := `
function check(v, msg) { if (!v) throw new Error(msg); }
check(domainOf('Shop <News@Mail.Shop.Example.com>') === 'mail.shop.example.com', 'domainOf');
check(domainOf('noaddress') === 'noaddress', 'domainOf without @');
check(baseDomainOf('mail.shop.example.com') === 'example.com', 'base');
check(baseDomainOf('news.bbc.co.uk') === 'bbc.co.uk', 'base co.uk');
check(baseDomainOf('example.com') === 'example.com', 'base short');
const E = 'ends with value', C = 'does contain value', Q = 'equal to value';
const c = (q, e) => ({ ruleType: 'from header', qualifier: q, expression: e });
check(subsumes(c(E, 'example.com'), c(E, 'mail.example.com')), 'subdomain covered');
check(subsumes(c(E, 'ample.com'), c(E, 'example.com')), 'plain suffix, as Mail matches');
check(subsumes(c(E, '.example.com'), c(E, 'a.example.com')), 'leading dot');
check(subsumes(c(C, 'shop'), c(Q, 'a@shop.com')), 'contains covers equals');
check(!subsumes(c(E, 'example.com'), c(E, 'example.com')), 'identical is not subsumption');
check(!subsumes(c(E, 'x.com'), { ruleType: 'subject header', qualifier: E, expression: 'a.x.com' }), 'type differs');
return 'passed';
`
	if got := runJXATest(t, withStub(jsLib+"\n"+analysisJS+"\n"+checks)); got != "passed" {
		t.Fatalf("got %q", got)
	}
}
