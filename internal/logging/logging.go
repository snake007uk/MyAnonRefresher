// Package logging builds the logger that writes to the console and a rotating file.
package logging

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/rs/zerolog"
	"gopkg.in/natefinch/lumberjack.v2"
)

// New returns a logger writing to console and to the file at path. The file
// rotates at 5 MB, keeps 2 compressed backups and drops them after 7 days.
// Close the returned io.Closer when done.
func New(path, level string, console io.Writer) (zerolog.Logger, io.Closer, error) {
	lvl, err := zerolog.ParseLevel(level)
	if err != nil {
		return zerolog.Nop(), nil, fmt.Errorf("invalid log level %q: %w", level, err)
	}

	// Fail now, with a clear message, if the log file can't be written.
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return zerolog.Nop(), nil, fmt.Errorf("creating log folder: %w", err)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return zerolog.Nop(), nil, fmt.Errorf("opening log file: %w", err)
	}
	f.Close()

	zerolog.TimeFieldFormat = time.RFC3339
	file := &lumberjack.Logger{
		Filename:   path,
		MaxSize:    5,
		MaxBackups: 2,
		MaxAge:     7,
		Compress:   true,
	}
	out := zerolog.MultiLevelWriter(
		zerolog.ConsoleWriter{Out: console, TimeFormat: time.RFC3339},
		file,
	)
	logger := zerolog.New(out).Level(lvl).With().Timestamp().Logger()
	return logger, file, nil
}
