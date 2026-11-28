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
	Error     = log.New(os.Stdout, "[ERROR] ", loggerFlags)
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
		errorFile, err := openLogFile(filepath.Join(logsDir, "error.log"))
		if err != nil {
			setupErr = err
			return
		}
		accessFile, err := openLogFile(filepath.Join(logsDir, "access.log"))
		if err != nil {
			setupErr = err
			return
		}
		operationFile, err := openLogFile(filepath.Join(logsDir, "operation.log"))
		if err != nil {
			setupErr = err
			return
		}

		appWriter := io.MultiWriter(os.Stdout, appFile)
		errorWriter := io.MultiWriter(os.Stdout, appFile, errorFile)
		accessWriter := io.MultiWriter(os.Stdout, accessFile)
		operationWriter := io.MultiWriter(os.Stdout, operationFile)

		App = log.New(appWriter, "[APP] ", loggerFlags)
		Error = log.New(errorWriter, "[ERROR] ", loggerFlags)
		Access = log.New(accessWriter, "[ACCESS] ", loggerFlags)
		Operation = log.New(operationWriter, "[OP] ", loggerFlags)

		log.SetOutput(appWriter)
		log.SetFlags(loggerFlags)

		gin.DefaultWriter = accessWriter
		gin.DefaultErrorWriter = errorWriter
	})

	return setupErr
}

func openLogFile(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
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
