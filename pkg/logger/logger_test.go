package logger

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestLogRouting(t *testing.T) {
	if root := os.Getenv("ZEROONE_TEST_LOG_ROOT"); root != "" {
		if err := Setup(root); err != nil {
			t.Fatal(err)
		}
		Infof("app-event")
		Errorf("error-event")
		Accessf("access-event")
		Operationf("audit-event")
		fmt.Fprintln(gin.DefaultWriter, "framework-event")
		fmt.Fprintln(os.Stderr, "process-event")
		return
	}

	for _, mode := range []string{"systemd", "nohup"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			logDir := filepath.Join(root, "logs")
			cmd := exec.Command(os.Args[0], "-test.run=^TestLogRouting$")
			cmd.Env = append(os.Environ(), "ZEROONE_TEST_LOG_ROOT="+root, "ZEROONE_LOG_NO_STDIO=0")
			if mode == "nohup" {
				cmd.Env = append(cmd.Env, "ZEROONE_LOG_NO_STDIO=1")
				if err := os.Mkdir(logDir, 0o700); err != nil {
					t.Fatal(err)
				}
				out, err := openLogFile(filepath.Join(logDir, "app.log"))
				if err != nil {
					t.Fatal(err)
				}
				defer out.Close()
				cmd.Stdout, cmd.Stderr = out, out
				if err := cmd.Run(); err != nil {
					t.Fatal(err)
				}
			} else {
				output, err := cmd.CombinedOutput()
				if err != nil || strings.Count(string(output), "error-event") != 1 {
					t.Fatalf("expected one copy of the error in the console: %s (%v)", output, err)
				}
			}

			events := map[string]string{
				"app-event": "app.log", "error-event": "app.log", "framework-event": "app.log",
				"access-event": "access.log", "audit-event": "operation.log",
			}
			if mode == "nohup" {
				events["process-event"] = "app.log"
			} else {
				events["process-event"] = ""
			}
			files, err := os.ReadDir(logDir)
			if err != nil || len(files) != 3 {
				t.Fatalf("expected three log files, got %v (%v)", files, err)
			}
			for _, file := range files {
				data, err := os.ReadFile(filepath.Join(logDir, file.Name()))
				if err != nil {
					t.Fatal(err)
				}
				for event, target := range events {
					want := 0
					if file.Name() == target {
						want = 1
					}
					if got := strings.Count(string(data), event); got != want {
						t.Errorf("%s contains %q %d times; want %d", file.Name(), event, got, want)
					}
				}
			}
		})
	}
}
