//go:build !darwin

package procscan

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
)

func list() []Proc {
	dirs, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	var out []Proc
	for _, d := range dirs {
		pid, err := strconv.Atoi(d.Name())
		if err != nil || pid == os.Getpid() {
			continue
		}
		fi, err := os.Stat("/proc/" + d.Name())
		if err != nil {
			continue
		}
		if st, ok := fi.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != os.Getuid() {
			continue
		}
		b, err := os.ReadFile("/proc/" + d.Name() + "/stat")
		if err != nil {
			continue
		}
		// pid (comm) state ppid pgrp session tty_nr …
		s := string(b)
		open, end := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
		if open < 0 || end < open {
			continue
		}
		name, rest := s[open+1:end], strings.Fields(s[end+1:])
		out = append(out, Proc{PID: pid, Name: name, Shell: isShell(name) && len(rest) > 4 && rest[4] != "0"})
	}
	return out
}

func environ(pid int) []byte {
	b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/environ", pid))
	return b
}
