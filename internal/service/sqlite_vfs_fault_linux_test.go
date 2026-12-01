//go:build linux

package service_test

import (
	"runtime"
	"syscall"
	"testing"
	"unsafe"

	tu "github.com/djshellshoxxx/circula/internal/testutil"
	"modernc.org/libc"
	sqlite3 "modernc.org/sqlite/lib"
)

type vfsFtruncate func(*libc.TLS, int32, sqlite3.Toff_t) int32

type walTruncateHook struct {
	original          vfsFtruncate
	wal               syscall.Stat_t
	armed             bool
	forwarded, failed int
	failedFD          int32
}

// SQLite's Unix VFS syscall table is process-global. Only the dedicated,
// single-connection test child installs this hook, synchronously around one
// checkpoint. The typed pointer keeps the callback state reachable by Go.
var childWALTruncate *walTruncateHook

func checkpointFtruncate(tls *libc.TLS, fd int32, length sqlite3.Toff_t) int32 {
	h := childWALTruncate
	var file syscall.Stat_t
	if length == 0 && syscall.Fstat(int(fd), &file) == nil && file.Dev == h.wal.Dev && file.Ino == h.wal.Ino {
		if h.armed {
			h.armed = false
			h.failed++
			h.failedFD = fd
			libc.AtomicStorePInt32(libc.X__errno_location(tls), int32(syscall.EIO))
			return -1
		}
		h.forwarded++
	}
	return h.original(tls, fd, length)
}

func withWALTruncateHook(t *testing.T, path string, armed bool, checkpoint func()) *walTruncateHook {
	t.Helper()
	h := &walTruncateHook{armed: armed, failedFD: -1}
	tu.Must(0, syscall.Stat(path+"-wal", &h.wal))
	tls := libc.NewTLS()
	defer tls.Close()
	name := tu.Must(libc.CString("ftruncate"))
	defer libc.Xfree(tls, name)
	addr := sqlite3.Xsqlite3_vfs_find(tls, 0)
	if addr == 0 {
		t.Fatal("missing default SQLite VFS")
	}
	// sqlite3_vfs_find returns the address of SQLite's static VFS. Read
	// its translated function-value words the same way ccgo calls them.
	vfs := *(**sqlite3.Tsqlite3_vfs)(unsafe.Pointer(&addr))
	if vfs.FiVersion < 3 || vfs.FxGetSystemCall == 0 || vfs.FxSetSystemCall == 0 {
		t.Fatal("default SQLite VFS lacks the syscall override API")
	}
	get := *(*func(*libc.TLS, uintptr, uintptr) uintptr)(unsafe.Pointer(&vfs.FxGetSystemCall))
	set := *(*func(*libc.TLS, uintptr, uintptr, uintptr) int32)(unsafe.Pointer(&vfs.FxSetSystemCall))
	saved := get(tls, addr, name)
	if saved == 0 || childWALTruncate != nil {
		t.Fatal("missing original ftruncate or nested VFS override")
	}
	h.original = *(*vfsFtruncate)(unsafe.Pointer(&saved))
	// modernc.org/sqlite's cFuncPointer supports named functions. Their
	// funcval has static lifetime; a closure or method value would not.
	entry := vfsFtruncate(checkpointFtruncate)
	replacement := *(*uintptr)(unsafe.Pointer(&entry))
	childWALTruncate = h
	defer func() { childWALTruncate = nil }()
	if rc := set(tls, addr, name, replacement); rc != sqlite3.SQLITE_OK {
		t.Fatalf("install ftruncate callback: SQLite code %d", rc)
	}
	defer func() {
		if rc := set(tls, addr, name, saved); rc != sqlite3.SQLITE_OK || get(tls, addr, name) != saved {
			t.Fatalf("restore original ftruncate callback: SQLite code %d", rc)
		}
	}()
	if get(tls, addr, name) != replacement {
		t.Fatal("VFS did not install the ftruncate callback")
	}
	runtime.GC()
	checkpoint()
	return h
}
