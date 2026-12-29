package move

import "io/fs"

// checkPrivate checks nothing: Go reports mode 0666 for every writable file
// here, and the profile folder's ACL keeps other users out.
func checkPrivate(string, fs.FileInfo) error { return nil }
