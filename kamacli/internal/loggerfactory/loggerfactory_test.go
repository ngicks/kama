package loggerfactory

import (
	"log/slog"
	"testing"

	"github.com/spf13/cobra"
	"gotest.tools/v3/assert"
)

func TestReadEnv(t *testing.T) {
	t.Run("hyphenated app name maps to underscored prefix", func(t *testing.T) {
		c := &Config{Format: "json", Level: slog.LevelInfo}

		err := ReadEnv(c, "my-tool", []string{
			"MY_TOOL_LOG_FORMAT=text",
			"MY_TOOL_LOG_LEVEL=debug",
		})
		if err != nil {
			t.Fatalf("ReadEnv: %v", err)
		}

		if !c.Enabled {
			t.Fatalf("Enabled = false, want true")
		}

		if c.Format != "text" {
			t.Fatalf("Format = %q, want %q", c.Format, "text")
		}

		if c.Level != slog.LevelDebug {
			t.Fatalf("Level = %v, want %v", c.Level, slog.LevelDebug)
		}
	})

	t.Run("missing vars leave config untouched", func(t *testing.T) {
		c := &Config{Format: "json", Level: slog.LevelInfo}
		if err := ReadEnv(c, "mytool", []string{"OTHER=1"}); err != nil {
			t.Fatalf("ReadEnv: %v", err)
		}

		if c.Enabled {
			t.Fatalf("Enabled = true, want false")
		}

		if c.Format != "json" {
			t.Fatalf("Format = %q, want %q", c.Format, "json")
		}
	})

	t.Run("empty value leaves field untouched", func(t *testing.T) {
		c := &Config{Format: "json", Level: slog.LevelInfo}
		if err := ReadEnv(c, "mytool", []string{"MYTOOL_LOG_FORMAT="}); err != nil {
			t.Fatalf("ReadEnv: %v", err)
		}

		if c.Enabled {
			t.Fatalf("Enabled = true, want false (empty value should not enable)")
		}

		if c.Format != "json" {
			t.Fatalf("Format = %q, want %q", c.Format, "json")
		}
	})

	t.Run("only level set still enables", func(t *testing.T) {
		c := &Config{Format: "json", Level: slog.LevelInfo}
		if err := ReadEnv(c, "mytool", []string{"MYTOOL_LOG_LEVEL=warn"}); err != nil {
			t.Fatalf("ReadEnv: %v", err)
		}

		if !c.Enabled {
			t.Fatalf("Enabled = false, want true")
		}

		if c.Level != slog.LevelWarn {
			t.Fatalf("Level = %v, want %v", c.Level, slog.LevelWarn)
		}
	})

	t.Run("invalid value returns error", func(t *testing.T) {
		c := &Config{Format: "json", Level: slog.LevelInfo}

		err := ReadEnv(c, "mytool", []string{"MYTOOL_LOG_FORMAT=xml"})
		if err == nil {
			t.Fatalf("expected error for invalid format")
		}
	})

	t.Run("case-insensitive values", func(t *testing.T) {
		c := &Config{Format: "json", Level: slog.LevelInfo}
		if err := ReadEnv(c, "mytool", []string{
			"MYTOOL_LOG_FORMAT=TEXT",
			"MYTOOL_LOG_LEVEL=Trace",
		}); err != nil {
			t.Fatalf("ReadEnv: %v", err)
		}

		if c.Format != "text" {
			t.Fatalf("Format = %q, want %q", c.Format, "text")
		}

		if c.Level != LevelTrace {
			t.Fatalf("Level = %v, want %v", c.Level, LevelTrace)
		}
	})

	t.Run("malformed entries are skipped", func(t *testing.T) {
		c := &Config{Format: "json", Level: slog.LevelInfo}
		if err := ReadEnv(c, "mytool", []string{
			"NOTANENV", // no '='
			"MYTOOL_LOG_LEVEL=info",
		}); err != nil {
			t.Fatalf("ReadEnv: %v", err)
		}

		if !c.Enabled {
			t.Fatalf("Enabled = false, want true")
		}
	})
}

func TestReadEnvBelowFlags(t *testing.T) {
	cases := []struct {
		name   string
		args   []string
		env    []string
		format string
		level  slog.Level
	}{
		{
			name:   "a format flag wins",
			args:   []string{"--log=json"},
			env:    []string{"APP_LOG_FORMAT=text"},
			format: "json",
			level:  slog.LevelInfo,
		},
		{
			name:   "a level flag wins",
			args:   []string{"--log-level=warn"},
			env:    []string{"APP_LOG_LEVEL=debug"},
			format: "json",
			level:  slog.LevelWarn,
		},
		{
			name:   "a bare flag gives no format",
			args:   []string{"--log"},
			env:    []string{"APP_LOG_FORMAT=text"},
			format: "text",
			level:  slog.LevelInfo,
		},
		{
			name:   "a format flag leaves the level to the environment",
			args:   []string{"--log=text"},
			env:    []string{"APP_LOG_LEVEL=debug"},
			format: "text",
			level:  slog.LevelDebug,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cmd := &cobra.Command{Use: "app"}
			config := RegisterFlags(cmd)
			assert.NilError(t, cmd.ParseFlags(c.args))

			assert.NilError(t, ReadEnv(config, "app", c.env))
			assert.Assert(t, config.Enabled)
			assert.Equal(t, config.Format, c.format)
			assert.Equal(t, config.Level, c.level)
		})
	}
}
