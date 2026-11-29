package mime

import (
	"bytes"
	"fmt"
	"io"
	"os"
)

// sniffLimit is the size of the head Sniff reads: the whole ladder below is
// decided by the first bytes, and 8 KiB covers every magic prefix plus enough
// text to find a NUL or control byte in a real file (plan §5.2: "Sniff
// (path) (Type, error) — <= 8 KiB").
const sniffLimit = 8 * 1024

// Sniff reports the content type of a file from its first bytes, without
// looking at the name. It is the fallback FromPath uses when no glob fits
// (the ".conf" case, F5), and it never consults /usr/share/mime/magic: the
// ladder in sniffBytes is the eight measured branches of plan §5.2/F30,
// nothing more. Reading fails => an error, never a guess.
func Sniff(path string) (Type, error) {
	head, err := readHead(path)
	if err != nil {
		return "", err
	}
	return sniffBytes(head, int64(len(head))), nil
}

// readHead reads at most sniffLimit bytes of path. A short read is normal
// (every small file), an empty one means a zero-size file, and any other
// error — missing file, permission, a directory — is returned as-is so
// FromPath can say so instead of guessing.
func readHead(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("sniff %s: %w", path, err)
	}
	defer f.Close()

	buf := make([]byte, sniffLimit)
	n, err := io.ReadFull(f, buf)
	if err == io.EOF || err == io.ErrUnexpectedEOF {
		err = nil // short file: n bytes of head is the whole story
	}
	if err != nil {
		return nil, fmt.Errorf("sniff %s: %w", path, err)
	}
	return buf[:n], nil
}

// Magic prefixes, verbatim from the F30 oracle table. A branch may not be
// added, removed or reordered without re-measuring against gio and xdg-mime.
var (
	pdfMagic   = []byte("%PDF-")
	zipMagic   = []byte("PK\x03\x04")
	gzipMagic  = []byte{0x1f, 0x8b}
	bzip2Magic = []byte("BZh")
	zstdMagic  = []byte{0x28, 0xb5, 0x2f, 0xfd}
	elfMagic   = []byte{0x7f, 'E', 'L', 'F'}
	xmlMagic   = []byte("<?xml")
	shebMagic  = []byte("#!")
)

// sniffBytes is the whole sniff ladder, factored out of Sniff so the F30
// golden table can be asserted without a filesystem. head is the first bytes
// of the file (at most sniffLimit), total the size of what was there to read
// (>= len(head)); only the zero-size branch looks at total.
//
// The branches, and the four corrections to the pre-measurement version that
// F30 forced (each listed with the row that proves it):
//
//  1. empty                        -> application/x-zerosize   (empty file)
//  2. "#!"                         -> text/x-shellscript       (sheb.conf)
//  3. magic prefixes               -> pdf/zip/gzip/bzip2/zstd/ELF/xml
//     "\x7fELF" is x-executable, NOT x-sharedlib (a shared library is
//     libGL.so.1, which is sharedlib via the *.so.[0-9]* glob, never from
//     content); "<?xml" is application/xml (text/xml is its alias).
//     gzip, zstd and bzip2 were missing from the old ladder entirely.
//  4. NUL or a C0 control byte     -> application/octet-stream ("abc\x00def",
//     "\x1b[0m", xz "\x5d\x00\x00=", Matroska "\x1a\x45\xdf\xa3")
//  5. everything else              -> text/plain
//     Correction: invalid UTF-8 ALONE is text/plain ("a\xff\xfdbb"), not
//     octet-stream — 0x80-0xff are neither NUL nor C0, so no branch fires.
//
// The magic prefixes are checked before the control-byte branch on purpose:
// gzip opens with 0x1f, a C0 byte, and is still application/gzip.
func sniffBytes(head []byte, total int64) Type {
	// 1. Zero-size.
	if len(head) == 0 || total == 0 {
		return "application/x-zerosize"
	}
	// 2. Shebang: an executable script is a script whatever it contains.
	if bytes.HasPrefix(head, shebMagic) {
		return "text/x-shellscript"
	}
	// 3. Magic prefixes (F30).
	switch {
	case bytes.HasPrefix(head, pdfMagic):
		return "application/pdf"
	case bytes.HasPrefix(head, zipMagic):
		return "application/zip"
	case bytes.HasPrefix(head, gzipMagic):
		return "application/gzip"
	case bytes.HasPrefix(head, bzip2Magic):
		return "application/x-bzip2"
	case bytes.HasPrefix(head, zstdMagic):
		return "application/zstd"
	case bytes.HasPrefix(head, elfMagic):
		return "application/x-executable"
	case bytes.HasPrefix(head, xmlMagic):
		return "application/xml"
	}
	// 4. NUL or a C0 control byte (other than the five whitespace ones) is
	// binary. DEL (0x7f) and the Latin-1/UTF-8 tail bytes 0x80-0xff are NOT:
	// invalid UTF-8 alone answers text/plain (F30).
	for _, c := range head {
		if c < 0x20 && c != '\t' && c != '\n' && c != '\v' && c != '\f' && c != '\r' {
			return "application/octet-stream"
		}
	}
	// 5. Everything else.
	return "text/plain"
}
