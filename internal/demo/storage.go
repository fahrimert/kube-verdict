package demo

import (
	"errors"
	"fmt"
	"io"
	"os"
)

const payload = "kube-verdict-demo\n"

func checkWritable(dir string) error {
	return withTempFile(dir, writePayload)
}

func writePayload(f *os.File) error {
	_, err := f.WriteString(payload)
	return err
}

func checkRoundTrip(dir string) error {
	return withTempFile(dir, func(f *os.File) error {
		if err := writePayload(f); err != nil {
			return err
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return err
		}
		data, err := io.ReadAll(io.LimitReader(f, int64(len(payload)+1)))
		if err != nil {
			return err
		}
		if string(data) != payload {
			return errors.New("temporary file content mismatch")
		}
		return nil
	})
}

func withTempFile(dir string, check func(*os.File) error) (err error) {
	f, err := os.CreateTemp(dir, "kube-verdict-*")
	if err != nil {
		return fmt.Errorf("create temporary file: %w", err)
	}
	// A probe succeeds only if its own file was closed and removed.
	defer func() {
		err = errors.Join(err, removeProbeFile(f), f.Close())
	}()
	return check(f)
}

func removeProbeFile(f *os.File) error {
	// Keep the original file open while checking the directory entry.
	original, err := f.Stat()
	if err != nil {
		return err
	}
	current, err := os.Lstat(f.Name())
	if err != nil {
		return err
	}
	if !os.SameFile(original, current) {
		return errors.New("temporary file replaced before cleanup")
	}
	return os.Remove(f.Name())
}
