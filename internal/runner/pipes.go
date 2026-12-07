package runner

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"sync/atomic"
	"syscall"
	"unsafe"
)

// Pipe is data the command can read once, at Path. It never reaches the disk,
// and only the command and what it starts can open it.
type Pipe struct {
	Data []byte
	// Unread is set when the command has ended: how much of Data it left.
	Unread int
	fd     int
	r      int
	wrote  atomic.Int64
}

const (
	topFD = 63 // as shells do for <(...): out of the way of a script's own 3 to 9
	lowFD = 20
)

// inherited reports a descriptor this process got from its parent and will
// pass on, such as a shell's own <(...).
func inherited(fd int) bool {
	flags, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(fd), syscall.F_GETFD, 0)
	return errno == 0 && flags&syscall.FD_CLOEXEC == 0
}

// NewPipes picks a place for each piece of data.
func NewPipes(data ...[]byte) ([]*Pipe, error) {
	var out []*Pipe
	for fd := topFD; fd >= lowFD && len(out) < len(data); fd-- {
		if !inherited(fd) {
			out = append(out, &Pipe{Data: data[len(out)], fd: fd})
		}
	}
	if len(out) < len(data) {
		return nil, errors.New("too many open files")
	}
	return out, nil
}

// Path is where the command finds the data.
func (p *Pipe) Path() string { return "/dev/fd/" + strconv.Itoa(p.fd) }

// startWithPipes runs start with the pipes attached to cmd. finish must be called when
// the command has ended.
func startWithPipes(cmd *exec.Cmd, pipes []*Pipe, start func() error) (finish func(), err error) {
	if len(pipes) == 0 {
		return func() {}, start()
	}
	// ExtraFiles covers every number up to ours. Those the command would have
	// inherited anyway are passed on as they are.
	files := make([]*os.File, topFD-2)
	for fd := 3; fd <= topFD; fd++ {
		if inherited(fd) {
			files[fd-3] = os.NewFile(uintptr(fd), "inherited")
		}
	}
	var ends []*os.File // the write ends
	abandon := func() {
		for _, w := range ends {
			w.Close()
		}
		for _, p := range pipes {
			if p.r > 0 {
				files[p.fd-3].Close()
			}
		}
	}
	for _, p := range pipes {
		// Not os.Pipe: the command must get a blocking descriptor.
		var fds [2]int
		syscall.ForkLock.RLock()
		err := syscall.Pipe(fds[:])
		if err == nil {
			syscall.CloseOnExec(fds[0])
			syscall.CloseOnExec(fds[1])
		}
		syscall.ForkLock.RUnlock()
		if err != nil {
			abandon()
			return nil, err
		}
		p.r = fds[0]
		ends = append(ends, os.NewFile(uintptr(fds[1]), "pipe"))
		files[p.fd-3] = os.NewFile(uintptr(p.r), "pipe")
	}
	for len(files) > 0 && files[len(files)-1] == nil {
		files = files[:len(files)-1]
	}
	cmd.ExtraFiles = files
	if err := start(); err != nil {
		abandon()
		return nil, err
	}
	for i, p := range pipes {
		go func(w *os.File) {
			defer w.Close()
			for rest := p.Data; len(rest) > 0; { // small steps, to know how far it got
				n, err := w.Write(rest[:min(len(rest), 4096)])
				p.wrote.Add(int64(n))
				if err != nil { // nobody can read it any more
					return
				}
				rest = rest[n:]
			}
		}(ends[i])
	}
	return func() {
		for _, p := range pipes {
			p.Unread = min(len(p.Data)-int(p.wrote.Load())+waiting(p.r), len(p.Data))
			files[p.fd-3].Close() // lets a writer nobody reads from stop
		}
		runtime.KeepAlive(files)
	}, nil
}

// waiting returns how many bytes are in the pipe, without taking them: a
// program that moved to the background may still read them.
func waiting(fd int) int {
	if runtime.GOOS == "darwin" {
		var st syscall.Stat_t
		if syscall.Fstat(fd, &st) != nil {
			return 0
		}
		return int(st.Size)
	}
	n := int32(0)
	const fionread = 0x541b // Linux on amd64, arm64 and most others
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), fionread, uintptr(unsafe.Pointer(&n))); errno != 0 {
		return 0
	}
	return int(n)
}
