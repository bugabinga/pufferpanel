package files

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/bodgit/sevenzip"
	"github.com/stangelandcl/ppmd"
)

// ppmdMethodID is the 7z coder ID of PPMd (03 04 01 in 7zFormat.txt).
var ppmdMethodID = []byte{0x03, 0x04, 0x01}

var registerCappedSevenZipPpmdOnce sync.Once

// registerCappedSevenZipPpmd replaces the PPMd decompressor that
// bodgit/sevenzip registers in its own init with a fork wrapper that enforces
// maxSevenZipPpmdMemory.
//
// The library exposes no size hook on its readers, and its PPMd decompressor
// forwards the coder properties to stangelandcl/ppmd, which allocates the
// declared model memory as one heap buffer while the decompressor is being
// built, before a single byte of archive data has been read. The byte-based
// limits in eachArchiveFile cannot bound an allocation that happens that
// early, so the decompressor registry is the only hook the fork has. The
// registration is process-wide and idempotent, and every fork extraction path
// runs through eachArchiveFile before any 7z folder reader is built.
func registerCappedSevenZipPpmd() {
	registerCappedSevenZipPpmdOnce.Do(func() {
		sevenzip.RegisterDecompressor(ppmdMethodID, cappedPpmdReader)
	})
}

// cappedPpmdReader mirrors the PPMd decompressor of bodgit/sevenzip, which
// lives in an internal package and cannot be imported, and refuses coder
// properties declaring more model memory than maxSevenZipPpmdMemory.
func cappedPpmdReader(props []byte, uncompressedSize uint64, readers []io.ReadCloser) (io.ReadCloser, error) {
	if len(readers) != 1 {
		return nil, errors.New("ppmd: need exactly one reader")
	}
	if len(props) != 5 {
		return nil, errors.New("ppmd: not enough properties")
	}
	memory := binary.LittleEndian.Uint32(props[1:])
	if memory > maxSevenZipPpmdMemory {
		return nil, fmt.Errorf("%w: 7z PPMd model memory %d MiB exceeds the %d MiB cap", ErrArchiveLimit, memory>>20, maxSevenZipPpmdMemory>>20)
	}
	model, err := ppmd.NewH7zReader(readers[0], int(props[0]), int(memory), int(uncompressedSize)) //nolint:gosec
	if err != nil {
		return nil, fmt.Errorf("ppmd: error creating reader: %w", err)
	}
	return &ppmdReadCloser{closer: readers[0], reader: &model}, nil
}

// ppmdReadCloser ties the PPMd model to the packed stream it reads, matching
// the lifetime of the bodgit decompressor it replaces.
type ppmdReadCloser struct {
	closer io.Closer
	reader io.Reader
}

var errPpmdClosed = errors.New("ppmd: already closed")

func (rc *ppmdReadCloser) Read(p []byte) (int, error) {
	if rc.reader == nil {
		return 0, errPpmdClosed
	}
	n, err := rc.reader.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		err = fmt.Errorf("ppmd: error reading: %w", err)
	}
	return n, err
}

func (rc *ppmdReadCloser) Close() error {
	var err error
	if rc.closer != nil {
		err = rc.closer.Close()
		rc.closer, rc.reader = nil, nil
	}
	if err != nil {
		return fmt.Errorf("ppmd: error closing: %w", err)
	}
	return nil
}
