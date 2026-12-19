package paasctl

import (
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

// Verify the PTY and recorder independently of the currently missing human
// product behavior. Canonical EOF is sent as Ctrl-D on an empty input line.
func TestHumanPTYHarness(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal("Bash unavailable")
	}
	steps := []humanStep{{`Value: $`, "synthetic-answer\n"}, {`EOF: $`, "\x04"}}
	run := runHumanPTYCommand(t, scenario{}, steps, nil, []string{bash, "-c", `
[[ -t 0 && -t 1 && -t 2 ]] || exit 91
printf 'PTY verified\n'
kubectl config current-context || exit 92
printf 'Value: '
IFS= read -r value || exit 93
printf 'Received=%s\nEOF: ' "$value"
IFS= read -r value || exit 2
exit 94
`})
	run.conversation(t, len(steps), 2)
	if !strings.Contains(run.Text, "PTY verified") || !strings.Contains(run.Text, "Received=synthetic-answer") {
		t.Error("PTY did not deliver sequential ordinary line input")
	}
	if len(run.calls) != 1 || run.calls[0].Client != "kubectl" || strings.Join(run.calls[0].Args, " ") != "config current-context" {
		t.Error("PTY did not route client calls through the existing Go recorder")
	}
	assertHumanReadOnly(t, run)
}

// TestInteractivePromptsAreSequentialBoundedAndShareOperationLogic implements
// the inspected human scaffold's prompt/cancellation portion. Actual lifecycle
// execution and stage equivalence await the separately planned mutation slice.
func TestInteractivePromptsAreSequentialBoundedAndShareOperationLogic(t *testing.T) {
	t.Run("version is ordinary input and HTTP accepts indicated default", func(t *testing.T) {
		steps := []humanStep{
			{humanVersionQuestion, "not-a-release\n"},
			{humanVersionQuestion, "operator-v1.2.3\n"},
			{humanNetworkInput, "\n"},
			{humanConfirmQuestion, "\n"},
		}
		run := runHumanPTY(t, scenario{ingress: "one"}, steps, nil, "install", "--no-color")
		if run.conversation(t, len(steps), 0) {
			if regexp.MustCompile(`(?i)default[^\n]*operator-v`).MatchString(run.Chunks[0]) {
				t.Error("missing target version was given an arbitrary release default")
			}
			for _, chunk := range run.Chunks[:2] {
				if regexp.MustCompile(humanClassQuestion + "|" + humanNetworkQuestion).MatchString(chunk) {
					t.Error("a later question was emitted before the version was resolved")
				}
			}
			assertHumanHTTPMenu(t, run.Chunks[2])
			if regexp.MustCompile(humanClassQuestion).MatchString(run.Text) {
				t.Error("single discovered class was not selected automatically")
			}
			assertHumanSummary(t, run.Chunks[3], "operator-v1.2.3", "edge-main", "http")
		}
		assertHumanCancelled(t, run)
	})
	t.Run("multiple classes require explicit numbered choice despite default class", func(t *testing.T) {
		steps := []humanStep{
			{humanClassInput, "\n"},
			{humanClassInput, "99\n"},
			{humanClassInput, "2\n"},
			{humanNetworkInput, "invalid\n"},
			{humanNetworkInput, "\n"},
			{humanConfirmQuestion, "no\n"},
		}
		run := runHumanPTY(t, scenario{ingress: "many"}, steps, nil, "install", "--version", "operator-v1.2.3", "--no-color")
		if run.conversation(t, len(steps), 0) {
			menu := run.Chunks[0]
			for _, choice := range []string{`(?im)^\s*1[.) :]+\s*edge-main\b`, `(?im)^\s*2[.) :]+\s*edge-other\b`} {
				if !regexp.MustCompile(choice).MatchString(menu) {
					t.Error("IngressClass choice is not an explicit numbered menu")
				}
			}
			for _, chunk := range run.Chunks[:3] {
				if regexp.MustCompile(humanVersionQuestion + "|" + humanNetworkQuestion).MatchString(chunk) {
					t.Error("invalid class selection repeated an unrelated question or advanced early")
				}
			}
			if regexp.MustCompile(humanClassQuestion + "|" + humanVersionQuestion).MatchString(run.Chunks[4]) {
				t.Error("invalid network input restarted already resolved questions")
			}
			assertHumanHTTPMenu(t, run.Chunks[3])
			assertHumanSummary(t, run.Chunks[5], "edge-other", "http", "operator-v1.2.3")
		}
		assertHumanCancelled(t, run)
	})
	t.Run("HTTPS asks missing identifiers one at a time and validates only that question", func(t *testing.T) {
		steps := []humanStep{
			{humanNetworkInput, "2\n"},
			{humanHTTPQuestion, "unsafe/name\n"},
			{humanHTTPQuestion, strings.Repeat("a", 64) + "\n"},
			{humanHTTPQuestion, "\n"},
			{humanHTTPSQuestion, "\n"},
			{humanResolverQuestion, "\n"},
			{humanConfirmQuestion, "n\n"},
		}
		run := runHumanPTY(t, scenario{ingress: "one"}, steps, nil, "install", "--version", "operator-v1.2.3", "--no-color")
		if run.conversation(t, len(steps), 0) {
			assertHumanHTTPMenu(t, run.Chunks[0])
			for _, chunk := range run.Chunks[1:4] {
				if !strings.Contains(chunk, "web") {
					t.Error("HTTP entrypoint question does not indicate its documented web default")
				}
				if regexp.MustCompile(humanHTTPSQuestion + "|" + humanResolverQuestion + "|" + humanNetworkQuestion).MatchString(chunk) {
					t.Error("HTTP entrypoint validation repeated or exposed an unrelated question")
				}
			}
			if !strings.Contains(run.Chunks[4], "websecure") || !strings.Contains(run.Chunks[5], "letsencrypt") {
				t.Error("HTTPS entrypoint/resolver questions omit documented defaults")
			}
			assertHumanSummary(t, run.Chunks[6], "traefik-https", "web", "websecure", "letsencrypt")
		}
		assertHumanCancelled(t, run)
	})
	t.Run("update asks only unresolved target version and preserves known configuration", func(t *testing.T) {
		steps := []humanStep{{humanVersionQuestion, "operator-v1.2.4\n"}, {humanConfirmQuestion, "no\n"}}
		run := runHumanPTY(t, scenario{installation: "installed", ingress: "many"}, steps, nil, "update", "--no-color")
		if run.conversation(t, len(steps), 0) {
			for _, question := range []string{humanClassQuestion, humanNetworkQuestion, humanHTTPQuestion, humanHTTPSQuestion, humanResolverQuestion} {
				if regexp.MustCompile(question).MatchString(run.Text) {
					t.Error("update reprompted for an already known setting")
				}
			}
			assertHumanSummary(t, run.Chunks[1], "operator-v1.2.4", "edge-main", "http", "demo")
		}
		assertHumanCancelled(t, run)
	})
	t.Run("uninstall default preserves applications and does not suggest implicit destruction", func(t *testing.T) {
		steps := []humanStep{{humanConfirmQuestion, "\n"}}
		run := runHumanPTY(t, scenario{installation: "installed"}, steps, nil, "uninstall", "--no-color")
		if run.conversation(t, len(steps), 0) {
			assertHumanSummary(t, run.Chunks[0], "preserv", "application", "crd", "namespace")
			for _, question := range []string{humanVersionQuestion, humanClassQuestion, humanNetworkQuestion} {
				if regexp.MustCompile(question).MatchString(run.Text) {
					t.Error("uninstall asked an unrelated or implicitly destructive configuration question")
				}
			}
		}
		assertHumanCancelled(t, run)
	})
	for _, tc := range []struct {
		name, question string
		args           []string
	}{
		{"missing-version", humanVersionQuestion, []string{"install", "--no-color"}},
		{"confirmation", humanConfirmQuestion, []string{"install", "--version", "operator-v1.2.3", "--ingress-class", "edge-main", "--network-mode", "http", "--no-color"}},
	} {
		t.Run("EOF/"+tc.name, func(t *testing.T) {
			run := runHumanPTY(t, scenario{ingress: "one"}, []humanStep{{tc.question, "\x04"}}, nil, tc.args...)
			run.conversation(t, 1, 2)
			assertHumanReadOnly(t, run)
		})
	}
	t.Run("complete yes inputs skip all questions even in a TTY", func(t *testing.T) {
		for _, command := range []string{"install", "update", "uninstall"} {
			t.Run(command, func(t *testing.T) {
				state := "installed"
				args := []string{command, "--yes", "--no-color"}
				if command != "uninstall" {
					args = append(args, "--version", "operator-v1.2.4", "--ingress-class", "edge-main", "--network-mode", "http",
						"--traefik-http-entrypoint", "web", "--traefik-https-entrypoint", "websecure", "--traefik-certificate-resolver", "letsencrypt")
				}
				if command == "install" {
					state = "absent"
				}
				run := runHumanPTY(t, scenario{installation: state}, nil, nil, args...)
				t.Logf("complete --yes PTY result: exit=%d timedOut=%t", run.Exit, run.TimedOut)
				if run.TimedOut || run.Exit == 2 {
					t.Error("complete --yes input blocked or was classified as missing input")
				}
				assertHumanNoQuestions(t, run.Text)
				assertHumanNoRedraw(t, run.Text)
				// No mutation-stage assertions: this baseline truthfully exits 5
				// because execution is unavailable. All clients are still fake.
			})
		}
	})
	t.Run("plan inspects without questions even in a TTY", func(t *testing.T) {
		for _, tc := range []struct {
			args  []string
			state string
			exit  int
		}{
			{[]string{"install", "--plan", "--no-color"}, "absent", 2},
			{[]string{"install", "--plan", "--version", "operator-v1.2.3", "--no-color"}, "absent", 0},
			{[]string{"update", "--plan", "--no-color"}, "installed", 2},
			{[]string{"uninstall", "--plan", "--no-color"}, "installed", 0},
		} {
			run := runHumanPTY(t, scenario{installation: tc.state}, nil, nil, tc.args...)
			run.conversation(t, 0, tc.exit)
			assertHumanNoQuestions(t, run.Text)
			assertHumanReadOnly(t, run)
		}
	})
}

func assertHumanHTTPMenu(t *testing.T, text string) {
	t.Helper()
	for _, pattern := range []string{`(?im)^\s*1[.) :]+[^\n]*\bhttp\b`, `(?im)^\s*2[.) :]+[^\n]*(?:traefik.?https|https)`} {
		if !regexp.MustCompile(pattern).MatchString(text) {
			t.Error("network selection is not numbered HTTP / Traefik HTTPS")
		}
	}
	if !regexp.MustCompile(`(?i)(?:http[^\n]*default|default[^\n]*(?:http|1)|\[1\]|\(1\))`).MatchString(text) {
		t.Error("network menu does not indicate HTTP/1 as its Enter default")
	}
}

// TestHumanDecorationAndStageOutputStayOutOfMachineOutput implements the human
// scaffold's decoration/isolation portion, not deferred mutation-stage output.
func TestHumanDecorationAndStageOutputStayOutOfMachineOutput(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  map[string]string
		args []string
	}{
		{"optional-color", nil, []string{"status"}},
		{"no-color-flag", nil, []string{"status", "--no-color"}},
		{"NO_COLOR", map[string]string{"NO_COLOR": "1"}, []string{"status"}},
	} {
		t.Run("TTY logo/"+tc.name, func(t *testing.T) {
			run := runHumanPTY(t, scenario{installation: "installed"}, nil, tc.env, tc.args...)
			run.conversation(t, 0, 0)
			assertHumanLogoOnce(t, run.Text)
			if tc.name != "optional-color" && strings.ContainsRune(run.Text, '\x1b') {
				t.Error("explicit no-color control did not suppress ANSI")
			}
			assertHumanNoQuestions(t, run.Text)
			assertHumanReadOnly(t, run)
			if len(run.calls) == 0 {
				t.Error("TTY status did not use the shared discovery/fake-client path")
			}
		})
	}
	for _, args := range [][]string{
		{"install", "--output", "json"},
		{"install", "--yes", "--output=json"},
		{"install", "--plan", "--output=json"},
		{"install", "--output=json", "--timeout", "0"},
		{"status", "--output=json"},
	} {
		t.Run("machine-under-PTY/"+strings.Join(args, "_"), func(t *testing.T) {
			run := runHumanPTY(t, scenario{installation: "absent"}, nil, nil, args...)
			exit := 2
			if args[0] == "status" {
				exit = 0
			}
			run.conversation(t, 0, exit)
			assertHumanNoQuestions(t, run.Text)
			assertHumanNoDecoration(t, run.Text)
			assertHumanReadOnly(t, run)
			mode := "execute"
			if args[0] == "status" {
				mode = "status"
			} else if containsArg(args, "--plan") {
				mode = "plan"
			}
			result := (cliRun{stdout: run.Text, calls: run.calls}).result(t, args[0], mode)
			if exit == 2 && args[len(args)-1] != "0" && (result.Status != "incomplete" || !containsInput(result.Missing, "version")) {
				t.Error("PTY machine execution did not report missing version without prompting")
			}
		})
	}
	t.Run("redirected human paths never prompt or decorate", func(t *testing.T) {
		for _, args := range [][]string{{"install"}, {"status"}, {"install", "--plan"}, {"uninstall"}} {
			run := runCLI(t, scenario{installation: "absent"}, args...)
			exit := 2
			if args[0] == "status" {
				exit = 0
			}
			run.wantExit(t, exit)
			run.assertReadOnly(t)
			assertHumanNoQuestions(t, run.stdout+run.stderr)
			assertHumanNoDecoration(t, run.stdout+run.stderr)
		}
	})
}

func assertHumanNoDecoration(t *testing.T, text string) {
	t.Helper()
	if strings.ContainsRune(text, '\x1b') || strings.ContainsAny(text, "░▒▓█") {
		t.Error("machine/redirected output contains logo or ANSI decoration")
	}
}
