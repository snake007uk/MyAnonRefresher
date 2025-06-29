package Logging

import (
	"fmt"
	"github.com/natefinch/lumberjack"
	"github.com/rs/zerolog"
	"os"
	"time"
)

var Logger zerolog.Logger

func SetupLogging() {

	// Set global time format
	zerolog.TimeFieldFormat = time.RFC3339

	// Console writer (human-readable)
	consoleWriter := zerolog.ConsoleWriter{
		Out:        os.Stderr,
		TimeFormat: time.RFC3339,
	}

	file, err := os.OpenFile("/tmp/app.log", os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0644)
	if err != nil {
		panic(fmt.Errorf("failed to truncate log file: %w", err))
	}
	file.Close()
	fileWriter := &lumberjack.Logger{
		Filename:   "/tmp/app.log", // Set your desired path
		MaxSize:    5,              // Max size in MB before rotation
		MaxBackups: 2,              // Max number of old log files
		MaxAge:     7,              // Max days to retain
		Compress:   true,           // Compress rotated files
	}

	// Multi-writer: logs to both console and file
	multiWriter := zerolog.MultiLevelWriter(consoleWriter, fileWriter)

	// Build logger
	logger := zerolog.New(multiWriter).
		With().
		Timestamp().
		Caller().
		Logger()

	Logger = logger

	Logger.Debug().Msg("Debug logging enabled")
	Logger.Info().Msg("Logging initialized")
}
