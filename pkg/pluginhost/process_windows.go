//go:build windows

package pluginhost

import (
	"math"
	"os/exec"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"gitlab.com/phpboyscout/go/errors"
)

// processGroup is the kill-on-close job the plugin runs in (spec 0223 D41).
// Closing the host's handle, which a hard kill of the host also does, ends
// the plugin and every process it started that did not leave the job.
type processGroup struct {
	job windows.Handle
}

// pluginProcAttr starts the plugin suspended, so it is in its job before any
// of its code runs, and in its own console process group, so the console's
// Ctrl-C reaches the host alone and the host asks the plugin to stop (D39).
func pluginProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{CreationFlags: windows.CREATE_SUSPENDED | windows.CREATE_NEW_PROCESS_GROUP}
}

// startGroup puts the suspended plugin in a new kill-on-close job, then lets
// it run.
func startGroup(cmd *exec.Cmd) (processGroup, error) {
	job, err := killOnCloseJob()
	if err != nil {
		return processGroup{}, err
	}

	g := processGroup{job: job}

	pid, ok := windowsPID(cmd.Process.Pid)
	if !ok {
		g.close()

		return processGroup{}, errors.Newf("the plugin's process ID %d is out of range", cmd.Process.Pid)
	}

	if err := assignToJob(job, pid); err != nil {
		g.close()

		return processGroup{}, err
	}

	if err := resumeProcess(pid); err != nil {
		g.kill()
		g.close()

		return processGroup{}, err
	}

	return g, nil
}

func killOnCloseJob() (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, errors.Wrap(err, "creating the plugin's job")
	}

	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION

	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE

	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		_ = windows.CloseHandle(job)

		return 0, errors.Wrap(err, "setting the plugin's job to end with the host")
	}

	return job, nil
}

func assignToJob(job windows.Handle, pid uint32) error {
	process, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		return errors.Wrap(err, "opening the plugin to put it in its job")
	}
	defer func() { _ = windows.CloseHandle(process) }()

	return errors.Wrap(windows.AssignProcessToJobObject(job, process), "putting the plugin in its job")
}

// resumeProcess starts the threads of a process created suspended. Go's
// exec closes the thread handle CreateProcess returns, so the threads are
// found by snapshot; a suspended new process has only its first.
func resumeProcess(pid uint32) error {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return errors.Wrap(err, "finding the plugin's thread")
	}
	defer func() { _ = windows.CloseHandle(snap) }()

	entry := windows.ThreadEntry32{Size: uint32(unsafe.Sizeof(windows.ThreadEntry32{}))}

	resumed := 0

	for err = windows.Thread32First(snap, &entry); err == nil; err = windows.Thread32Next(snap, &entry) {
		if entry.OwnerProcessID != pid {
			continue
		}

		if err := resumeThread(entry.ThreadID); err != nil {
			return err
		}

		resumed++
	}

	if resumed == 0 {
		return errors.New("the plugin has no thread to resume")
	}

	return nil
}

func resumeThread(id uint32) error {
	thread, err := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, id)
	if err != nil {
		return errors.Wrap(err, "opening the plugin's thread")
	}
	defer func() { _ = windows.CloseHandle(thread) }()

	if _, err := windows.ResumeThread(thread); err != nil {
		return errors.Wrap(err, "resuming the plugin")
	}

	return nil
}

// windowsPID converts a process ID to Windows' DWORD.
func windowsPID(pid int) (uint32, bool) {
	if pid < 0 || pid > math.MaxUint32 {
		return 0, false
	}

	return uint32(pid), true
}

// kill ends every process in the job.
func (g processGroup) kill() {
	_ = windows.TerminateJobObject(g.job, 1)
}

// close lets go of the job, which ends whatever the plugin left running in it.
// close ends what is left in the job and waits, up to jobDrainLimit, for it
// to empty, so no process still runs the private copy when its directory is
// removed. Kill-on-close alone ends them after the handle closes, too late
// for the removal.
func (g processGroup) close() {
	if g.job == 0 {
		return
	}

	_ = windows.TerminateJobObject(g.job, 1)

	for deadline := time.Now().Add(jobDrainLimit); time.Now().Before(deadline) && g.active() > 0; {
		time.Sleep(jobDrainPoll)
	}

	_ = windows.CloseHandle(g.job)
}

const (
	jobDrainLimit = 2 * time.Second
	jobDrainPoll  = 10 * time.Millisecond
)

// jobAccounting is JOBOBJECT_BASIC_ACCOUNTING_INFORMATION, which x/sys does
// not declare.
type jobAccounting struct {
	TotalUserTime, TotalKernelTime, ThisPeriodTotalUserTime, ThisPeriodTotalKernelTime int64
	TotalPageFaultCount, TotalProcesses, ActiveProcesses, TotalTerminatedProcesses     uint32
}

// active is how many processes the job still holds, or 0 when the job cannot
// say.
func (g processGroup) active() uint32 {
	var info jobAccounting

	if err := windows.QueryInformationJobObject(g.job, windows.JobObjectBasicAccountingInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil); err != nil {
		return 0
	}

	return info.ActiveProcesses
}
