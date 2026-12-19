//go:build darwin || freebsd || netbsd || openbsd

package store

import "syscall"

const platformSupportsSHMMmap = true

func openReadOnlyFD(path string) int {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return -1
	}
	return fd
}

func closeReadOnlyFD(fd int) {
	if fd >= 0 {
		_ = syscall.Close(fd)
	}
}

func fstatStamp(fd int) (uint64, int64, int64, bool) {
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil || st.Nlink == 0 {
		return 0, 0, 0, false
	}
	return uint64(st.Ino), st.Size, st.Mtimespec.Nano(), true
}

func statPathStamp(path string) (uint64, int64, int64, bool) {
	var st syscall.Stat_t
	if err := syscall.Stat(path, &st); err != nil || st.Nlink == 0 {
		return 0, 0, 0, false
	}
	return uint64(st.Ino), st.Size, st.Mtimespec.Nano(), true
}

func preadReadOnlyFD(fd int, buf []byte, offset int64) (int, error) {
	return syscall.Pread(fd, buf, offset)
}

func mmapReadOnlySHM(fd int, size int64) []byte {
	if fd < 0 || size < shmMmapBytes {
		return nil
	}
	data, err := syscall.Mmap(fd, 0, shmMmapBytes, syscall.PROT_READ, syscall.MAP_SHARED)
	if err != nil {
		return nil
	}
	return data
}

func munmapReadOnlySHM(data []byte) {
	if len(data) > 0 {
		_ = syscall.Munmap(data)
	}
}
