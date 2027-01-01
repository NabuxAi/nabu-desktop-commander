//go:build windows

package main

import (
	"os"
	"syscall"
	"unsafe"
)

var (
	localKernel        = syscall.NewLazyDLL("kernel32.dll")
	procCreateJob      = localKernel.NewProc("CreateJobObjectW")
	procSetJobInfo     = localKernel.NewProc("SetInformationJobObject")
	procAssignJob      = localKernel.NewProc("AssignProcessToJobObject")
	localJobHandle     uintptr
	localJobLimitClass = uintptr(9) // JobObjectExtendedLimitInformation
)

// JOBOBJECT_EXTENDED_LIMIT_INFORMATION
type localJobLimits struct {
	ProcessTime, JobTime  int64
	Flags                 uint32
	MinSet, MaxSet        uintptr
	ActiveProcesses       uint32
	Affinity              uintptr
	Priority, Scheduling  uint32
	IO                    [6]uint64
	ProcessMem, JobMem    uintptr
	PeakProcess, PeakJobs uintptr
}

// tieToThisProcess makes Windows end p, and what p starts later, when this
// process ends for any reason. The job handle is kept open on purpose: Windows
// closes it with the process, and that is what ends the job.
func tieToThisProcess(p *os.Process) error {
	if localJobHandle == 0 {
		h, _, e := procCreateJob.Call(0, 0)
		if h == 0 {
			return e
		}
		limits := localJobLimits{Flags: 0x2000} // JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
		if ok, _, e := procSetJobInfo.Call(h, localJobLimitClass, uintptr(unsafe.Pointer(&limits)), unsafe.Sizeof(limits)); ok == 0 {
			_ = syscall.CloseHandle(syscall.Handle(h))
			return e
		}
		localJobHandle = h
	}
	const terminateAndSetQuota = 0x0001 | 0x0100
	h, e := syscall.OpenProcess(terminateAndSetQuota, false, uint32(p.Pid))
	if e != nil {
		return e
	}
	defer syscall.CloseHandle(h)
	if ok, _, e := procAssignJob.Call(localJobHandle, uintptr(h)); ok == 0 {
		return e
	}
	return nil
}
