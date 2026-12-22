// Package ostest gives tests the parts that differ between Unix and Windows:
// the user home, programs on PATH, and files that the system refuses to read
// or write.
//
// home.go sets the user home. ostest_unix.go and ostest_windows.go hold the
// programs and the refused files of each system.
package ostest
