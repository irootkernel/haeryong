package memfs_test

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"sync"
	"syscall"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/testutil/memfs"
)

var _ = Describe("memfs", Label("unit"), func() {
	It("supports file creation, atomic temp+rename, permissions, directory listing, and removal without disk I/O", func() {
		fsys := memfs.New()
		Expect(fsys.MkdirAll("/workspace/data", 0700)).To(Succeed())

		tmp, err := fsys.CreateTemp("/workspace/data", ".stage-*.tmp")
		Expect(err).NotTo(HaveOccurred())
		_, err = tmp.Write([]byte("hello world"))
		Expect(err).NotTo(HaveOccurred())
		Expect(tmp.Sync()).To(Succeed())
		Expect(tmp.Close()).To(Succeed())

		tmpInfo, err := fsys.Lstat(tmp.Name())
		Expect(err).NotTo(HaveOccurred())
		Expect(tmpInfo.Mode().Perm()).To(Equal(fs.FileMode(0600)))

		Expect(fsys.Rename(tmp.Name(), "/workspace/data/final.txt")).To(Succeed())
		finalInfo, err := fsys.Stat("/workspace/data/final.txt")
		Expect(err).NotTo(HaveOccurred())
		Expect(fsys.SameFile(tmpInfo, finalInfo)).To(BeTrue())

		Expect(fsys.Chmod("/workspace/data/final.txt", 0640)).To(Succeed())
		chmodInfo, err := fsys.Stat("/workspace/data/final.txt")
		Expect(err).NotTo(HaveOccurred())
		Expect(chmodInfo.Mode().Perm()).To(Equal(fs.FileMode(0640)))

		got, err := fsys.ReadBytes("/workspace/data/final.txt")
		Expect(err).NotTo(HaveOccurred())
		Expect(string(got)).To(Equal("hello world"))
		Expect(fsys.Files()).To(Equal([]string{"/workspace/data/final.txt"}))

		entries, err := fsys.ReadDir("/workspace/data")
		Expect(err).NotTo(HaveOccurred())
		Expect(entries).To(HaveLen(1))
		Expect(entries[0].Name()).To(Equal("final.txt"))

		Expect(fsys.Remove("/workspace/data")).To(MatchError(syscall.ENOTEMPTY))
		Expect(fsys.RemoveAll("/workspace")).To(Succeed())
		Expect(fsys.Files()).To(BeEmpty())
	})

	It("supports symlinks, lstat vs stat, O_NOFOLLOW, loop detection, and unlinked open-file reads", func() {
		fsys := memfs.New()
		Expect(fsys.WriteBytes("/dir/target.txt", []byte("payload"), 0600)).To(Succeed())
		Expect(fsys.Symlink("target.txt", "/dir/link.txt")).To(Succeed())

		linkTarget, err := fsys.Readlink("/dir/link.txt")
		Expect(err).NotTo(HaveOccurred())
		Expect(linkTarget).To(Equal("target.txt"))

		lstat, err := fsys.Lstat("/dir/link.txt")
		Expect(err).NotTo(HaveOccurred())
		Expect(lstat.Mode() & fs.ModeSymlink).NotTo(BeZero())

		stat, err := fsys.Stat("/dir/link.txt")
		Expect(err).NotTo(HaveOccurred())
		Expect(stat.Mode().IsRegular()).To(BeTrue())

		raw, err := fsys.ReadFile("/dir/link.txt")
		Expect(err).NotTo(HaveOccurred())
		Expect(string(raw)).To(Equal("payload"))

		_, err = fsys.OpenFile("/dir/link.txt", os.O_RDONLY|syscall.O_NOFOLLOW, 0)
		Expect(errors.Is(err, syscall.ELOOP)).To(BeTrue())

		// Symlink loop detection.
		Expect(fsys.Symlink("b", "/dir/a")).To(Succeed())
		Expect(fsys.Symlink("a", "/dir/b")).To(Succeed())
		_, err = fsys.Stat("/dir/a")
		Expect(errors.Is(err, syscall.ELOOP)).To(BeTrue())

		// Open handle remains readable after unlinking the path (POSIX delivery copy).
		f, err := fsys.Open("/dir/target.txt")
		Expect(err).NotTo(HaveOccurred())
		Expect(fsys.Remove("/dir/target.txt")).To(Succeed())
		data, err := io.ReadAll(f)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(data)).To(Equal("payload"))
		Expect(f.Close()).To(Succeed())
	})

	It("injects EXDEV, EACCES, ENOSPC, and EIO faults deterministically", func() {
		fsys := memfs.New()
		Expect(fsys.WriteBytes("/src/a", []byte("123"), 0600)).To(Succeed())

		fsys.SetFault(func(op memfs.Op, p string) error {
			switch op {
			case memfs.OpRename:
				return syscall.EXDEV
			case memfs.OpChmod:
				return os.ErrPermission
			case memfs.OpWrite:
				return syscall.ENOSPC
			case memfs.OpSync:
				return syscall.EIO
			default:
				return nil
			}
		})

		Expect(errors.Is(fsys.Rename("/src/a", "/src/b"), syscall.EXDEV)).To(BeTrue())
		Expect(errors.Is(fsys.Chmod("/src/a", 0600), os.ErrPermission)).To(BeTrue())

		f, err := fsys.OpenFile("/src/a", os.O_RDWR, 0600)
		Expect(err).NotTo(HaveOccurred())
		_, err = f.Write([]byte("more"))
		Expect(errors.Is(err, syscall.ENOSPC)).To(BeTrue())
		Expect(errors.Is(f.Sync(), syscall.EIO)).To(BeTrue())
		Expect(f.Close()).To(Succeed())

		fsys.SetFault(nil)
		Expect(fsys.Rename("/src/a", "/src/b")).To(Succeed())
	})

	It("is race-safe under concurrent reads and writes", func() {
		fsys := memfs.New()
		Expect(fsys.MkdirAll("/conc", 0700)).To(Succeed())

		var wg sync.WaitGroup
		for i := 0; i < 12; i++ {
			wg.Add(1)
			go func(idx int) {
				defer GinkgoRecover()
				defer wg.Done()
				p := fmt.Sprintf("/conc/file-%d.txt", idx)
				Expect(fsys.WriteFile(p, []byte(fmt.Sprintf("val-%d", idx)), 0600)).To(Succeed())
				got, err := fsys.ReadBytes(p)
				Expect(err).NotTo(HaveOccurred())
				Expect(string(got)).To(Equal(fmt.Sprintf("val-%d", idx)))
			}(i)
		}
		wg.Wait()
		Expect(fsys.Files()).To(HaveLen(12))
	})

	It("updates parent directory ModTime on create, remove, mkdir, symlink, and rename while keeping ModTime unchanged on Chmod", func() {
		fsys := memfs.New()
		Expect(fsys.MkdirAll("/src", 0700)).To(Succeed())
		Expect(fsys.MkdirAll("/dst", 0700)).To(Succeed())

		statMod := func(p string) interface{} {
			info, err := fsys.Stat(p)
			Expect(err).NotTo(HaveOccurred())
			return info.ModTime()
		}

		// Create updates parent mtime.
		srcBefore := statMod("/src")
		Expect(fsys.WriteFile("/src/a.txt", []byte("hi"), 0600)).To(Succeed())
		srcAfterCreate := statMod("/src")
		Expect(srcAfterCreate).NotTo(Equal(srcBefore))

		// Chmod preserves file mtime (POSIX chmod updates ctime, not mtime).
		fileMtimeBefore := statMod("/src/a.txt")
		Expect(fsys.Chmod("/src/a.txt", 0640)).To(Succeed())
		Expect(statMod("/src/a.txt")).To(Equal(fileMtimeBefore))

		// Rename updates both old and new parent mtimes.
		dstBefore := statMod("/dst")
		Expect(fsys.Rename("/src/a.txt", "/dst/b.txt")).To(Succeed())
		srcAfterRename := statMod("/src")
		dstAfterRename := statMod("/dst")
		Expect(srcAfterRename).NotTo(Equal(srcAfterCreate))
		Expect(dstAfterRename).NotTo(Equal(dstBefore))

		// Mkdir and Symlink update parent mtime.
		Expect(fsys.Mkdir("/dst/sub", 0700)).To(Succeed())
		dstAfterMkdir := statMod("/dst")
		Expect(dstAfterMkdir).NotTo(Equal(dstAfterRename))

		Expect(fsys.Symlink("b.txt", "/dst/link")).To(Succeed())
		dstAfterSymlink := statMod("/dst")
		Expect(dstAfterSymlink).NotTo(Equal(dstAfterMkdir))

		// Remove updates parent mtime.
		Expect(fsys.Remove("/dst/link")).To(Succeed())
		Expect(statMod("/dst")).NotTo(Equal(dstAfterSymlink))
	})
})
