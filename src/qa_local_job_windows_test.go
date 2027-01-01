//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// A helper process ties a sleeping child to itself and is then killed outright.
func TestLocalJobEndsChildren(t *testing.T) {
	if os.Getenv("NABU_JOB_HELPER") == "1" {
		child := exec.Command("ping", "-n", "120", "127.0.0.1")
		if e := child.Start(); e != nil {
			fmt.Println("error", e)
			os.Exit(1)
		}
		if e := tieToThisProcess(child.Process); e != nil {
			fmt.Println("error", e)
			os.Exit(1)
		}
		fmt.Println(child.Process.Pid)
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	if n := unsafe.Sizeof(localJobLimits{}); strconv.IntSize == 64 && n != 144 {
		t.Fatal("wrong structure size ", n)
	}
	helper := exec.Command(os.Args[0], "-test.run=^TestLocalJobEndsChildren$")
	helper.Env = append(os.Environ(), "NABU_JOB_HELPER=1")
	out, e := helper.StdoutPipe()
	if e != nil {
		t.Fatal(e)
	}
	if e = helper.Start(); e != nil {
		t.Fatal(e)
	}
	var pid int
	if _, e = fmt.Fscan(out, &pid); e != nil {
		_ = helper.Process.Kill()
		t.Fatal(e)
	}
	h, e := syscall.OpenProcess(syscall.SYNCHRONIZE, false, uint32(pid))
	if e != nil {
		t.Fatal(e)
	}
	defer syscall.CloseHandle(h)
	if r, _ := syscall.WaitForSingleObject(h, 300); r != syscall.WAIT_TIMEOUT {
		t.Fatal("the child ended too early")
	}
	_ = helper.Process.Kill()
	_ = helper.Wait()
	if r, _ := syscall.WaitForSingleObject(h, 10000); r != syscall.WAIT_OBJECT_0 {
		t.Fatal("the child outlived the program that started it")
	}
}
