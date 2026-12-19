package cmd_test

import (
	"strings"
	"testing"
)

// TestConfigDir checks that the config dir comes from --config, then
// $HARNESSY_CONFIG, then ~/.config/harnessy. Each candidate holds a harness
// named after it, so the plan shows which one was used.
func TestConfigDir(t *testing.T) {
	for _, tt := range []struct {
		name string
		// env is the value of $HARNESSY_CONFIG.
		env   string
		files []string
		args  []string
	}{
		{
			name:  "flag wins over env",
			env:   "$CONFIG",
			files: []string{"$HOME/flag-config/harnesses/flag.yaml", "$CONFIG/harnesses/env.yaml", "$HOME/.config/harnessy/harnesses/default.yaml"},
			args:  []string{"plan", "--config", "$HOME/flag-config"},
		},
		{
			name:  "env wins over default",
			env:   "$CONFIG",
			files: []string{"$CONFIG/harnesses/env.yaml", "$HOME/.config/harnessy/harnesses/default.yaml"},
			args:  []string{"plan"},
		},
		{
			name:  "default without flag or env",
			files: []string{"$CONFIG/harnesses/env.yaml", "$HOME/.config/harnessy/harnesses/default.yaml"},
			args:  []string{"plan"},
		},
		{
			name:  "missing config dir fails",
			files: []string{"$CONFIG/harnesses/env.yaml"},
			args:  []string{"plan"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newSandbox(t, nil)
			expand := strings.NewReplacer("$HOME", s.home, "$CONFIG", s.config)
			t.Setenv("HARNESSY_CONFIG", expand.Replace(tt.env))
			for _, file := range tt.files {
				s.write(expand.Replace(file), "runtime: claude\ndir: ~/.claude-test\n")
			}
			var args []string
			for _, arg := range tt.args {
				args = append(args, expand.Replace(arg))
			}
			assertGolden(t, s.run(args...))
		})
	}
}
