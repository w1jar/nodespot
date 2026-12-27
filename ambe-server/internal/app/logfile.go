package app

import (
	"io"
	"os"
	"sync"
	"time"
)

// Stamped puts the time before each line, for a log that nobody else adds it
// to.
func Stamped(w io.Writer) io.Writer { return stamped{w} }

type stamped struct{ w io.Writer }

func (s stamped) Write(line []byte) (int, error) {
	b := append(time.Now().AppendFormat(nil, "2006-01-02 15:04:05 "), line...)
	if _, err := s.w.Write(b); err != nil {
		return 0, err
	}
	return len(line), nil
}

// LogFile is a log in a file. When the file has reached Max bytes it gets the
// name Old, in place of the one before, and a new one is begun.
type LogFile struct {
	Path, Old string
	Max       int64

	mu   sync.Mutex
	file *os.File
	size int64
}

// Write takes one line.
func (l *LogFile) Write(line []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file != nil && l.size+int64(len(line)) > l.Max {
		_ = l.file.Close()
		l.file = nil
		_ = os.Rename(l.Path, l.Old)
	}
	if l.file == nil {
		f, err := os.OpenFile(l.Path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			return 0, err
		}
		l.file, l.size = f, 0
		if st, err := f.Stat(); err == nil {
			l.size = st.Size()
		}
	}
	n, err := l.file.Write(line)
	l.size += int64(n)
	return n, err
}

// Close closes the file.
func (l *LogFile) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return nil
	}
	f := l.file
	l.file = nil
	return f.Close()
}
