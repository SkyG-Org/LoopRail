//go:build !linux

package notify

// Supported says whether this platform has a desktop notifier.
const Supported = false

func systemSink() (Sink, error) { return noopSink{}, nil }

func sendTest() (Server, error) { return Server{}, ErrUnsupported }

func probe() (Server, error) { return Server{}, ErrUnsupported }

// BusAvailable says why this machine has no session bus, or nil.
func BusAvailable() error { return ErrUnsupported }

// noopSink shows nothing.
type noopSink struct{}

func (noopSink) Send(Notification) (uint32, error) { return 0, nil }
func (noopSink) Close(uint32)                      {}
func (noopSink) Caps() Caps                        { return Caps{} }
