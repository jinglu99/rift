package protocol

import "testing"

func TestWhoGetsWhatALoginIsTold(t *testing.T) {
	const login = ModelSource("login:claude-code")
	maker, other := AllowedSource{Source: login}, AllowedSource{Source: login, Host: "b.example"}
	for _, c := range []struct {
		what    string
		info    AgentInfo
		host    string
		sources []AllowedSource
		may     bool
	}{
		{"the maker", AgentInfo{Kind: AgentClaudeCode, LoggedIn: true}, "", []AllowedSource{maker}, true},
		{"the maker, with only another allowed", AgentInfo{Kind: AgentClaudeCode, LoggedIn: true}, "", []AllowedSource{other}, false},
		{"another", AgentInfo{Kind: AgentClaudeCode, LoggedIn: true, SendsTo: &Recipient{To: "b.example"}}, "b.example", []AllowedSource{maker, other}, true},
		{"another, with only the maker allowed", AgentInfo{Kind: AgentClaudeCode, LoggedIn: true, SendsTo: &Recipient{To: "b.example"}}, "b.example", []AllowedSource{maker}, false},
		{"not known", AgentInfo{Kind: AgentClaudeCode, LoggedIn: true, SendsTo: &Recipient{}}, UnknownHost, []AllowedSource{maker, other}, false},
		{"no answer", AgentInfo{Kind: AgentClaudeCode}, UnknownHost, []AllowedSource{maker, other}, false},
		{"not known, though it is written there", AgentInfo{Kind: AgentClaudeCode}, UnknownHost, []AllowedSource{{Source: login, Host: UnknownHost}}, false},
		{"an agent that has one maker only", AgentInfo{Kind: AgentAntigravity}, "", nil, false},
	} {
		host := LoginHost(c.info)
		if host != c.host {
			t.Errorf("%s: host %q", c.what, host)
		}
		l := ModelLimit{On: true, Sources: c.sources}
		if l.Allows(login, host) != c.may {
			t.Errorf("%s: allowed %v", c.what, !c.may)
		}
		l.On = false
		if !l.Allows(login, host) {
			t.Errorf("%s: kept out without a limit", c.what)
		}
	}
	if (ModelLimit{On: true, Sources: []AllowedSource{maker, other}}).Within(ModelLimit{On: true, Sources: []AllowedSource{maker}}) {
		t.Error("one more who gets it is no more than before")
	}
}
