package digest

import "os"

// identity has no inode here, so replaced only sees a file that shrank.
// shortcut: enough for append-only transcripts, use the NTFS file index if something rewrites them.
func identity(os.FileInfo) (dev, ino uint64) { return 0, 0 }
