package main

// The program entry, and the reason there is one at all.
//
// `go build -buildmode=c-shared` requires package main with a main function; there is no
// other way to produce a .so from Go. The function is never called: the Android runtime
// loads the library and enters through JNI_OnLoad and the Java_* symbols, so a main that
// did anything would be code no one runs.
//
// The bridge is exercised by the tests in this package, which call the same methods the
// JNI layer does - so the two entry points cannot disagree about behaviour.

func main() {}
