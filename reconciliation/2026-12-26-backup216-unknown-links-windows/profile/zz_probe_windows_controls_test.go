//go:build windows

package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"unsafe"
)

func winProbeControlRefused(t *testing.T, path string) error {
	t.Helper()
	held, err := probeLockHeld(path)
	if held || err == nil {
		t.Fatalf("unsafe Windows probe result: held=%v err=%v", held, err)
	}
	return err
}

func winProbeControlBytes(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("probe fixture bytes changed: got=%q err=%v", got, err)
	}
}

func TestWindowsProbeRejectsInvalidObjects(t *testing.T) {
	t.Run("directory", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "evidence")
		want := []byte("directory child must survive\x00\xff")
		if err := os.WriteFile(path, want, 0o600); err != nil {
			t.Fatal(err)
		}
		fi, err := os.Lstat(dir)
		if err != nil || !fi.IsDir() {
			t.Fatalf("directory fixture not established: %v", err)
		}
		winProbeControlRefused(t, dir)
		winProbeControlBytes(t, path, want)
	})
	t.Run("embedded_nul", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "unchanged.lock")
		want := []byte("invalid path prefix must survive\x00\xff")
		if err := os.WriteFile(path, want, 0o600); err != nil {
			t.Fatal(err)
		}
		winProbeControlRefused(t, path+"\x00ignored")
		winProbeControlBytes(t, path, want)
	})
}

func TestWindowsProbeRejectsSymlinkObjects(t *testing.T) {
	for _, dangling := range []bool{false, true} {
		name := "regular_target"
		if dangling {
			name = "dangling_target"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			target := filepath.Join(dir, "target")
			link := filepath.Join(dir, "probe.lock")
			want := []byte("symlink target must survive\x00\xff")
			if !dangling {
				if err := os.WriteFile(target, want, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink(target, link); err != nil {
				t.Fatalf("Windows symlink fixture unavailable (not a passing skip): %v", err)
			}
			fi, err := os.Lstat(link)
			if err != nil || fi.Mode()&os.ModeSymlink == 0 {
				t.Fatalf("actual Windows symlink not established: %v", err)
			}
			if got, err := os.Readlink(link); err != nil || got != target {
				t.Fatalf("symlink target mismatch: %q %v", got, err)
			}
			if dangling {
				if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("dangling fixture target is not initially absent: %v", err)
				}
			} else {
				winProbeControlBytes(t, target, want)
			}
			winProbeControlRefused(t, link)
			if after, err := os.Lstat(link); err != nil || after.Mode()&os.ModeSymlink == 0 {
				t.Fatalf("probe changed symlink object: %v", err)
			}
			if got, err := os.Readlink(link); err != nil || got != target {
				t.Fatalf("probe changed symlink destination: %q %v", got, err)
			}
			if dangling {
				if _, err := os.Lstat(target); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("dangling target created or inspection failed: %v", err)
				}
			} else {
				winProbeControlBytes(t, target, want)
			}
		})
	}
}

// These helpers alter only the newly created regular file in this test's own
// TempDir. They never alter the directory, owner, group, SACL, token or privileges.
var winProbeControlAdvapi = syscall.NewLazyDLL("advapi32.dll")
var winProbeControlGetFileSecurity = winProbeControlAdvapi.NewProc("GetFileSecurityW")
var winProbeControlGetDACL = winProbeControlAdvapi.NewProc("GetSecurityDescriptorDacl")
var winProbeControlGetControl = winProbeControlAdvapi.NewProc("GetSecurityDescriptorControl")
var winProbeControlSetNamed = winProbeControlAdvapi.NewProc("SetNamedSecurityInfoW")
var winProbeControlSetFileSecurity = winProbeControlAdvapi.NewProc("SetFileSecurityW")

const winProbeControlDACLInfo = 0x00000004
const winProbeControlProtected = 0x80000000
const winProbeControlUnprotected = 0x20000000
const winProbeControlDACLProtected = 0x1000

type winProbeControlACLHeader struct {
	Revision uint8
	Sbz1     uint8
	Size     uint16
	ACECount uint16
	Sbz2     uint16
}

func winProbeControlReadDescriptor(path string) ([]byte, error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	var needed uint32
	ok, _, callErr := winProbeControlGetFileSecurity.Call(uintptr(unsafe.Pointer(p)), winProbeControlDACLInfo, 0, 0, uintptr(unsafe.Pointer(&needed)))
	if ok != 0 || !errors.Is(callErr, syscall.ERROR_INSUFFICIENT_BUFFER) || needed < 20 || needed > 1<<20 {
		return nil, fmt.Errorf("DACL size probe: ok=%d size=%d err=%v", ok, needed, callErr)
	}
	sd := make([]byte, needed)
	ok, _, callErr = winProbeControlGetFileSecurity.Call(uintptr(unsafe.Pointer(p)), winProbeControlDACLInfo, uintptr(unsafe.Pointer(&sd[0])), uintptr(len(sd)), uintptr(unsafe.Pointer(&needed)))
	if ok == 0 {
		return nil, fmt.Errorf("read DACL security descriptor: %w", callErr)
	}
	return sd, nil
}

func winProbeControlSnapshot(path string) ([]byte, bool, error) {
	sd, err := winProbeControlReadDescriptor(path)
	if err != nil {
		return nil, false, err
	}
	return winProbeControlDescriptorSnapshot(sd)
}

func winProbeControlDescriptorSnapshot(sd []byte) ([]byte, bool, error) {
	if len(sd) < 20 || len(sd) > 1<<20 {
		return nil, false, errors.New("invalid saved security descriptor length")
	}
	var ok uintptr
	var callErr error
	var present, defaulted int32
	var acl unsafe.Pointer
	ok, _, callErr = winProbeControlGetDACL.Call(uintptr(unsafe.Pointer(&sd[0])), uintptr(unsafe.Pointer(&present)), uintptr(unsafe.Pointer(&acl)), uintptr(unsafe.Pointer(&defaulted)))
	if ok == 0 || present == 0 || acl == nil {
		return nil, false, fmt.Errorf("fixture needs present non-NULL original DACL: ok=%d present=%d err=%v", ok, present, callErr)
	}
	base := uintptr(unsafe.Pointer(&sd[0]))
	limit := base + uintptr(len(sd))
	address := uintptr(acl)
	if address < base || address > limit-8 {
		return nil, false, errors.New("original ACL pointer outside security descriptor")
	}
	header := (*winProbeControlACLHeader)(acl)
	if header.Size < 8 || uintptr(header.Size) > limit-address {
		return nil, false, errors.New("invalid original ACL size")
	}
	aclBytes := append([]byte(nil), unsafe.Slice((*byte)(acl), int(header.Size))...)
	var control uint16
	var revision uint32
	ok, _, callErr = winProbeControlGetControl.Call(uintptr(unsafe.Pointer(&sd[0])), uintptr(unsafe.Pointer(&control)), uintptr(unsafe.Pointer(&revision)))
	runtime.KeepAlive(sd)
	if ok == 0 {
		return nil, false, fmt.Errorf("read DACL control: %w", callErr)
	}
	return aclBytes, control&winProbeControlDACLProtected != 0, nil
}

func winProbeControlSetDACL(path string, acl []byte, protected bool) error {
	if len(acl) < 8 {
		return errors.New("refuse NULL/truncated test ACL")
	}
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	flags := uintptr(winProbeControlDACLInfo | winProbeControlUnprotected)
	if protected {
		flags = winProbeControlDACLInfo | winProbeControlProtected
	}
	// SE_FILE_OBJECT=1; owner/group/SACL are deliberately NULL and not selected.
	code, _, _ := winProbeControlSetNamed.Call(uintptr(unsafe.Pointer(p)), 1, flags, 0, 0, uintptr(unsafe.Pointer(&acl[0])), 0)
	runtime.KeepAlive(acl)
	if code != 0 {
		return fmt.Errorf("set fixture DACL: %w", syscall.Errno(code))
	}
	return nil
}

// Restore the saved DACL from its original self-relative descriptor. The
// SetNamedSecurityInfo path used for fixture mutation applies inheritance rules;
// replaying its extracted ACL can therefore merge/rewrite inherited ACEs. This
// test-only low-level restore deliberately supplies the saved descriptor through
// SetFileSecurityW and selects ONLY DACL_SECURITY_INFORMATION. The saved
// descriptor carries the original protected bit; this path does not ask the
// inheritance-processing API to recompute an unprotected ACL. Exact ACL bytes
// and the protected bit are still required by the caller after this operation.
func winProbeControlRestoreDescriptor(path string, sd []byte, protected bool) error {
	_, savedProtected, err := winProbeControlDescriptorSnapshot(sd)
	if err != nil {
		return fmt.Errorf("refuse invalid saved DACL descriptor: %w", err)
	}
	if savedProtected != protected {
		return errors.New("saved descriptor protection does not match original snapshot")
	}
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	ok, _, callErr := winProbeControlSetFileSecurity.Call(uintptr(unsafe.Pointer(p)), winProbeControlDACLInfo, uintptr(unsafe.Pointer(&sd[0])))
	runtime.KeepAlive(sd)
	if ok == 0 {
		return fmt.Errorf("restore saved fixture DACL descriptor: %w", callErr)
	}
	return nil
}

func TestWindowsProbePreservesAccessDenied(t *testing.T) {
	path := filepath.Join(t.TempDir(), "denied.lock")
	want := []byte("denied fixture must survive\x00\xff")
	if err := os.WriteFile(path, want, 0o600); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("access-denied fixture is not a regular non-symlink: %v", err)
	}
	originalSD, err := winProbeControlReadDescriptor(path)
	if err != nil {
		t.Fatal(err)
	}
	original, protected, err := winProbeControlDescriptorSnapshot(originalSD)
	if err != nil {
		t.Fatal(err)
	}
	restored := false
	restore := func() error {
		if err := winProbeControlRestoreDescriptor(path, originalSD, protected); err != nil {
			return err
		}
		got, gotProtected, err := winProbeControlSnapshot(path)
		if err != nil || gotProtected != protected || !bytes.Equal(got, original) {
			return fmt.Errorf("original DACL/protection not restored: originalProtected=%v gotProtected=%v originalLength=%d gotLength=%d originalSHA256=%x gotSHA256=%x err=%v", protected, gotProtected, len(original), len(got), sha256.Sum256(original), sha256.Sum256(got), err)
		}
		restored = true
		return nil
	}
	// Registered BEFORE mutation: Fatal/setup/probe failures still attempt restoration.
	t.Cleanup(func() {
		if !restored {
			if err := restore(); err != nil {
				t.Errorf("restore temporary fixture DACL during cleanup: %v", err)
			}
		}
		if restored {
			if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, want) {
				t.Errorf("restored fixture bytes changed: %q %v", got, err)
			}
		}
	})
	// ACL_REVISION=2, AclSize=8, AceCount=0. Empty is deny-all; NULL is NOT.
	empty := []byte{2, 0, 8, 0, 0, 0, 0, 0}
	if err := winProbeControlSetDACL(path, empty, true); err != nil {
		t.Fatal(err)
	}
	f, openErr := os.Open(path)
	if f != nil {
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if !errors.Is(openErr, syscall.ERROR_ACCESS_DENIED) {
		t.Fatalf("fixture did not establish actual ERROR_ACCESS_DENIED: %v", openErr)
	}
	if err := winProbeControlRefused(t, path); !errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
		t.Fatalf("access-denied error was reclassified: %v", err)
	}
	if err := restore(); err != nil {
		t.Fatal(err)
	}
	winProbeControlBytes(t, path, want)
}
