package logger

import (
	"io"
	"log"
	"os"
	"path/filepath"
	"sync"

	"github.com/gin-gonic/gin"
)

const loggerFlags = log.LstdFlags | log.Lmicroseconds

var (
	App       = log.New(os.Stdout, "[APP] ", loggerFlags)
	Error     = log.New(os.Stderr, "[ERROR] ", loggerFlags)
	Access    = log.New(os.Stdout, "[ACCESS] ", loggerFlags)
	Operation = log.New(os.Stdout, "[OP] ", loggerFlags)

	setupOnce sync.Once
	setupErr  error
)

// Setup 初始化应用日志输出。
func Setup(rootDir string) error {
	setupOnce.Do(func() {
		logsDir := filepath.Join(rootDir, "logs")
		if err := os.MkdirAll(logsDir, 0o755); err != nil {
			setupErr = err
			return
		}

		appFile, err := openLogFile(filepath.Join(logsDir, "app.log"))
		if err != nil {
			setupErr = err
			return
		}
		accessFile, err := openLogFile(filepath.Join(logsDir, "access.log"))
		if err != nil {
			_ = appFile.Close()
			setupErr = err
			return
		}
		operationFile, err := openLogFile(filepath.Join(logsDir, "operation.log"))
		if err != nil {
			_ = appFile.Close()
			_ = accessFile.Close()
			setupErr = err
			return
		}

		// nohup already captures process stdout/stderr in app.log. Do not
		// mirror structured logs there again or mix access/audit into app.log.
		mirror := os.Getenv("ZEROONE_LOG_NO_STDIO") != "1"
		writer := func(file, stream *os.File) io.Writer {
			if mirror {
				return io.MultiWriter(file, stream)
			}
			return file
		}
		appWriter := writer(appFile, os.Stdout)
		errorWriter := writer(appFile, os.Stderr)
		accessWriter := writer(accessFile, os.Stdout)
		operationWriter := writer(operationFile, os.Stdout)

		App = log.New(appWriter, "[APP] ", loggerFlags)
		Error = log.New(errorWriter, "[ERROR] ", loggerFlags)
		Access = log.New(accessWriter, "[ACCESS] ", loggerFlags)
		Operation = log.New(operationWriter, "[OP] ", loggerFlags)

		log.SetOutput(appWriter)
		log.SetFlags(loggerFlags)

		gin.DefaultWriter = appWriter
		gin.DefaultErrorWriter = errorWriter
	})

	return setupErr
}

func openLogFile(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
}

func Infof(format string, args ...interface{}) {
	App.Printf(format, args...)
}

func Errorf(format string, args ...interface{}) {
	Error.Printf(format, args...)
}

func Accessf(format string, args ...interface{}) {
	Access.Printf(format, args...)
}

func Operationf(format string, args ...interface{}) {
	Operation.Printf(format, args...)
}

func Fatalf(format string, args ...interface{}) {
	Error.Printf(format, args...)
	os.Exit(1)
}
