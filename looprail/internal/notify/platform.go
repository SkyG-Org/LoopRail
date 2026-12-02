package notify

import (
	"errors"
	"testing"
)

// errTestBinary keeps a test binary off the desktop.
var errTestBinary = errors.New("off in a test binary")

// platformSink is the sink of this machine: in a test binary only the
// file a test names, else the desktop's notification server.
func platformSink(s Settings) (Sink, error) {
	if testing.Testing() {
		if s.TestSink == "" {
			return nil, errTestBinary
		}
		return &fileSink{path: s.TestSink}, nil
	}
	return systemSink()
}

// testNotification is the sample looprail notify test sends.
var testNotification = Notification{Key: keyTest}

// keyTest is the key of the sample notification.
const keyTest = "test"

// SendTest sends one sample notification to this machine's notification
// server, and says which server took it.
func SendTest(s Settings) (Server, error) {
	if testing.Testing() && s.TestSink != "" {
		_, err := (&fileSink{path: s.TestSink}).Send(testNotification)
		return Server{Name: "test sink"}, err
	}
	if testing.Testing() {
		return Server{}, errTestBinary
	}
	return sendTest()
}

// Probe says which notification server this machine has, without showing
// anything. In a test binary it finds none.
func Probe() (Server, error) {
	if testing.Testing() {
		return Server{}, errTestBinary
	}
	return probe()
}
