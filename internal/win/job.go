package win

import (
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

var jobHeldUntilExit windows.Handle

func EndWithThisProcess(p *os.Process) error {
	var err error
	jobHeldUntilExit, err = windows.CreateJobObject(nil, nil)
	if err != nil {
		return err
	}
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{
		LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | windows.JOB_OBJECT_LIMIT_SILENT_BREAKAWAY_OK,
	}}
	if _, err := windows.SetInformationJobObject(jobHeldUntilExit, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		return err
	}
	process, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, uint32(p.Pid))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(process)
	err = windows.AssignProcessToJobObject(jobHeldUntilExit, process)
	if ended, _ := windows.WaitForSingleObject(process, 0); ended == windows.WAIT_OBJECT_0 {
		return nil
	}
	return err
}
