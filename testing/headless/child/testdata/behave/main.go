// Command behave is a well-behaved child for the runner's tests:
//
//	behave exit CODE         prints to both streams and exits with CODE
//	behave print BYTES       writes BYTES bytes to stdout and exits 0
//	behave sleep DURATION    sleeps, then exits 0
//	behave fork              starts "behave sleep 30s", prints its pid, sleeps
//	behave leave DURATION    starts "behave sleep 8s" with its output in a
//	                         session of its own, prints its pid, sleeps
//	behave term              kills itself with SIGTERM
package main

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func main() {
	arg := ""
	if len(os.Args) > 2 {
		arg = os.Args[2]
	}
	switch os.Args[1] {
	case "exit":
		code, _ := strconv.Atoi(arg)
		fmt.Println("out")
		fmt.Fprintln(os.Stderr, "err")
		os.Exit(code)
	case "print":
		n, _ := strconv.Atoi(arg)
		os.Stdout.WriteString(strings.Repeat("x", n))
	case "sleep":
		d, _ := time.ParseDuration(arg)
		time.Sleep(d)
	case "fork":
		c := exec.Command(os.Args[0], "sleep", "30s")
		if err := c.Start(); err != nil {
			panic(err)
		}
		fmt.Println(c.Process.Pid)
		time.Sleep(30 * time.Second)
	case "leave":
		c := exec.Command(os.Args[0], "sleep", "8s")
		c.Stdout, c.Stderr = os.Stdout, os.Stderr
		c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err := c.Start(); err != nil {
			panic(err)
		}
		fmt.Println(c.Process.Pid)
		d, _ := time.ParseDuration(arg)
		time.Sleep(d)
	case "term":
		syscall.Kill(os.Getpid(), syscall.SIGTERM)
		time.Sleep(10 * time.Second)
	}
}
