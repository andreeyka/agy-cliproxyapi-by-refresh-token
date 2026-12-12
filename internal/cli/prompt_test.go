package cli

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

func TestSelectMode(t *testing.T) {
	for _, tc := range []struct {
		name, mode, reply, want string
		interactive, wantPrompt bool
	}{
		{name: "interactive proxy default", interactive: true, reply: "\n", want: modeProxy, wantPrompt: true},
		{name: "interactive Orca", interactive: true, reply: "2\r\n", want: modeOrca, wantPrompt: true},
		{name: "interactive agy", interactive: true, reply: "3\n", want: modeAgy, wantPrompt: true},
		{name: "removed import choice", interactive: true, reply: "4\n", wantPrompt: true},
		{name: "retry bad choice", interactive: true, reply: "9\n1\n", want: modeProxy, wantPrompt: true},
		{name: "cancel", interactive: true, wantPrompt: true},
		{name: "piped token", reply: "1//token\n", want: modeProxy},
		{name: "explicit Orca", mode: modeOrca, interactive: true, want: modeOrca},
		{name: "explicit CPA", mode: modeProxy, interactive: true, want: modeProxy},
		{name: "explicit agy", mode: modeAgy, interactive: true, want: modeAgy},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := strings.NewReader(tc.reply)
			var prompt bytes.Buffer
			got, err := selectMode(tc.mode, tc.interactive, input, &prompt)
			if got != tc.want || (err != nil) != (tc.want == "") {
				t.Fatalf("got %q, %v", got, err)
			}
			if (prompt.Len() != 0) != tc.wantPrompt || (!tc.wantPrompt && input.Len() != len(tc.reply)) {
				t.Fatal("unexpected prompt or input consumed")
			}
		})
	}
}

func TestMenuExplainsInvalidChoice(t *testing.T) {
	var prompt bytes.Buffer
	mode, err := selectMode("", true, strings.NewReader("9\ncpa\n"), &prompt)
	if err != nil || mode != modeProxy {
		t.Fatalf("could not select cpa after an invalid choice: %v", err)
	}
	for _, want := range []string{"AgyGate", "CLIProxyAPI", "Orca", "Antigravity CLI", "Enter 1, 2, or 3", "[1]"} {
		if !strings.Contains(prompt.String(), want) {
			t.Errorf("menu is missing %q", want)
		}
	}
}

func TestAgyConfirmation(t *testing.T) {
	for reply, want := range map[string]bool{"\n": false, "n\n": false, "y\n": true, "YES\n": true} {
		var prompt bytes.Buffer
		got, err := confirm(lineReader(strings.NewReader(reply)), &prompt, "Replace?")
		if err != nil || got != want || !strings.Contains(prompt.String(), "[y/N]") {
			t.Errorf("reply %q: got %v, %v", reply, got, err)
		}
	}
	if _, err := confirm(lineReader(strings.NewReader("")), io.Discard, "Replace?"); err == nil {
		t.Error("closed input was treated as consent")
	}
}
