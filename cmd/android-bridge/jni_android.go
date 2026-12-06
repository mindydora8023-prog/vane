//go:build android && cgo

package main

// The JNI surface: a JavaVM, two cached method ids, and eight entry points.
//
// This is the whole of the language boundary, and it is thin on purpose. Every call
// converts strings, calls the Go bridge, and returns a string or a boolean; nothing but
// primitives crosses. That is what makes the c-shared build a drop-in replacement for
// what gomobile bind would have produced, without depending on gomobile's code generator
// or its Go version constraints.
//
// All JNI work happens in C, not in Go. Calling a JNI function pointer from Go means
// re-declaring the whole JNIEnv vtable, which is a hundred function pointers of
// hand-written ABI; a static helper in the preamble is the same code with the headers
// doing the work. Go only passes strings and numbers across, which is what cgo is for.
//
// Three rules hold throughout:
//
//	Every callback checks JNI's exception state before returning. A pending exception
//	left unchecked makes the next JNI call undefined, and the symptom is a crash
//	somewhere unrelated.
//
//	Strings are released. GetStringUTFChars allocates, and the resolver runs on every new
//	connection - a leak here is not theoretical.
//
//	A thread is detached only if this call attached it. Detaching a thread that was
//	already attached takes the runtime down.

/*
#include <jni.h>
#include <stdlib.h>
#include <string.h>

static JavaVM *g_vm = NULL;
static jclass g_bridge_class = NULL;
static jmethodID g_protect_fd = NULL;
static jmethodID g_resolve_package = NULL;
static jmethodID g_protect_secret = NULL;
static jmethodID g_unprotect_secret = NULL;

// vane_env returns a JNIEnv for the current thread, attaching it when necessary.
//
// The out-parameter reports whether this call attached the thread; only an attached
// thread may be detached.
static JNIEnv *vane_env(int *attached) {
    JNIEnv *env = NULL;
    *attached = 0;
    if (g_vm == NULL) {
        return NULL;
    }
    jint status = (*g_vm)->GetEnv(g_vm, (void **)&env, JNI_VERSION_1_6);
    if (status == JNI_OK) {
        return env;
    }
    if (status == JNI_EDETACHED) {
        if ((*g_vm)->AttachCurrentThread(g_vm, &env, NULL) != JNI_OK) {
            return NULL;
        }
        *attached = 1;
        return env;
    }
    return NULL;
}

// vane_copy_jstring turns a Java string into a C string the Go side owns.
//
// A jstring is not a char*: it is a handle into the JVM's heap, readable only through the
// JNIEnv that produced it. Copying here, on the thread that owns the env, is what lets Go
// free the copy with C.free after C.GoString - which is the only lifetime that spans the
// cgo call safely.
static char *vane_copy_jstring(JNIEnv *env, jstring value) {
    if (env == NULL || value == NULL) {
        return NULL;
    }
    const char *chars = (*env)->GetStringUTFChars(env, value, NULL);
    if (chars == NULL) {
        return NULL;
    }
    char *copy = strdup(chars);
    (*env)->ReleaseStringUTFChars(env, value, chars);
    return copy;
}

// vane_jni_on_load caches the class and the two callback ids.
static int vane_jni_on_load(JavaVM *vm) {
    g_vm = vm;

    JNIEnv *env = NULL;
    if ((*vm)->GetEnv(vm, (void **)&env, JNI_VERSION_1_6) != JNI_OK) {
        return 0;
    }

    jclass local = (*env)->FindClass(env, "dev/vane/vpn/NativeBridge");
    if (local == NULL || (*env)->ExceptionCheck(env)) {
        (*env)->ExceptionClear(env);
        return 0;
    }
    g_bridge_class = (jclass)(*env)->NewGlobalRef(env, local);
    (*env)->DeleteLocalRef(env, local);
    if (g_bridge_class == NULL) {
        return 0;
    }

    g_protect_fd = (*env)->GetStaticMethodID(env, g_bridge_class, "protectFd", "(I)Z");
    g_resolve_package = (*env)->GetStaticMethodID(env, g_bridge_class, "resolvePackageName",
        "(ILjava/lang/String;ILjava/lang/String;I)Ljava/lang/String;");

    // The Keystore callbacks. Both are always declared on NativeBridge, so a miss here is
    // a renamed or re-signed method and must fail OnLoad loudly: a silently absent
    // Keystore would surface much later, as a sync that cannot store a password.
    g_protect_secret = (*env)->GetStaticMethodID(env, g_bridge_class, "protectSecret", "([B)[B");
    g_unprotect_secret = (*env)->GetStaticMethodID(env, g_bridge_class, "unprotectSecret", "([B)[B");

    if ((*env)->ExceptionCheck(env)) {
        (*env)->ExceptionClear(env);
        return 0;
    }
    return 1;
}

// vane_protect_fd asks Kotlin to keep one socket out of the tunnel.
static int vane_protect_fd(int fd) {
    if (g_bridge_class == NULL || g_protect_fd == NULL) {
        return 0;
    }
    int attached = 0;
    JNIEnv *env = vane_env(&attached);
    if (env == NULL) {
        return 0;
    }
    jboolean keep = (*env)->CallStaticBooleanMethod(env, g_bridge_class, g_protect_fd, (jint)fd);
    int protected = (keep == JNI_TRUE) ? 1 : 0;
    if ((*env)->ExceptionCheck(env)) {
        (*env)->ExceptionClear(env);
        protected = 0;
    }
    if (attached) {
        (*g_vm)->DetachCurrentThread(g_vm);
    }
    return protected;
}

// vane_resolve_package asks Kotlin which app owns a connection.
//
// The answer is copied into the caller's buffer and the Java string released here,
// because releasing it from Go would mean holding a JNIEnv across a goroutine that may
// resume on another thread.
static int vane_resolve_package(int protocol, const char *src_ip, int src_port,
                                const char *dst_ip, int dst_port,
                                char *out, int out_len) {
    if (out == NULL || out_len <= 0) {
        return 0;
    }
    out[0] = '\0';

    int attached = 0;
    JNIEnv *env = vane_env(&attached);
    if (env == NULL || g_bridge_class == NULL || g_resolve_package == NULL) {
        if (attached) {
            (*g_vm)->DetachCurrentThread(g_vm);
        }
        return 0;
    }

    int written = 0;
    jstring j_src = (*env)->NewStringUTF(env, (src_ip == NULL) ? "" : src_ip);
    if (j_src == NULL || (*env)->ExceptionCheck(env)) {
        // Out of memory, or a string that could not be encoded. The method call below
        // would run with a pending exception, which is undefined, so it is skipped.
        (*env)->ExceptionClear(env);
        if (j_src != NULL) {
            (*env)->DeleteLocalRef(env, j_src);
        }
        if (attached) {
            (*g_vm)->DetachCurrentThread(g_vm);
        }
        return 0;
    }
    jstring j_dst = (*env)->NewStringUTF(env, (dst_ip == NULL) ? "" : dst_ip);
    if (j_dst == NULL || (*env)->ExceptionCheck(env)) {
        (*env)->ExceptionClear(env);
        if (j_dst != NULL) {
            (*env)->DeleteLocalRef(env, j_dst);
        }
        (*env)->DeleteLocalRef(env, j_src);
        if (attached) {
            (*g_vm)->DetachCurrentThread(g_vm);
        }
        return 0;
    }

    jstring result = (jstring)(*env)->CallStaticObjectMethod(env, g_bridge_class,
        g_resolve_package, (jint)protocol, j_src, (jint)src_port, j_dst, (jint)dst_port);
    if ((*env)->ExceptionCheck(env)) {
        (*env)->ExceptionClear(env);
    } else if (result != NULL) {
        const char *chars = (*env)->GetStringUTFChars(env, result, NULL);
        if (chars != NULL) {
            strncpy(out, chars, (size_t)out_len - 1);
            out[out_len - 1] = '\0';
            written = 1;
            (*env)->ReleaseStringUTFChars(env, result, chars);
        }
        (*env)->DeleteLocalRef(env, result);
    }

    (*env)->DeleteLocalRef(env, j_src);
    (*env)->DeleteLocalRef(env, j_dst);

    if (attached) {
        (*g_vm)->DetachCurrentThread(g_vm);
    }
    return written;
}

// vane_call_secret_method runs a static byte[]->byte[] method and copies the answer out.
//
// The copy happens in C for the same reason the package name does: the JVM owns the array
// and a JNIEnv is only valid on the thread that produced it, so the release has to happen
// here rather than in a goroutine that may resume elsewhere. Returns 1 on success; the
// caller frees *out with free().
static int vane_call_secret_method(jmethodID method, const unsigned char *in, int in_len,
                                   unsigned char **out, int *out_len) {
    if (out == NULL || out_len == NULL) {
        return 0;
    }
    *out = NULL;
    *out_len = 0;
    if (g_bridge_class == NULL || method == NULL || in == NULL || in_len <= 0) {
        return 0;
    }

    int attached = 0;
    JNIEnv *env = vane_env(&attached);
    if (env == NULL) {
        return 0;
    }

    int ok = 0;
    jbyteArray input = (*env)->NewByteArray(env, (jsize)in_len);
    if (input != NULL && !(*env)->ExceptionCheck(env)) {
        (*env)->SetByteArrayRegion(env, input, 0, (jsize)in_len, (const jbyte *)in);
        if ((*env)->ExceptionCheck(env)) {
            (*env)->ExceptionClear(env);
        } else {
            jbyteArray result = (jbyteArray)(*env)->CallStaticObjectMethod(
                env, g_bridge_class, method, input);
            if ((*env)->ExceptionCheck(env)) {
                (*env)->ExceptionClear(env);
            } else if (result != NULL) {
                jsize result_len = (*env)->GetArrayLength(env, result);
                if ((*env)->ExceptionCheck(env)) {
                    (*env)->ExceptionClear(env);
                } else if (result_len > 0) {
                    unsigned char *copy = (unsigned char *)malloc((size_t)result_len);
                    if (copy != NULL) {
                        (*env)->GetByteArrayRegion(env, result, 0, result_len, (jbyte *)copy);
                        if ((*env)->ExceptionCheck(env)) {
                            (*env)->ExceptionClear(env);
                            free(copy);
                        } else {
                            *out = copy;
                            *out_len = (int)result_len;
                            ok = 1;
                        }
                    }
                }
                (*env)->DeleteLocalRef(env, result);
            }
        }
        (*env)->DeleteLocalRef(env, input);
    } else {
        if ((*env)->ExceptionCheck(env)) {
            (*env)->ExceptionClear(env);
        }
        if (input != NULL) {
            (*env)->DeleteLocalRef(env, input);
        }
    }

    if (attached) {
        (*g_vm)->DetachCurrentThread(g_vm);
    }
    return ok;
}

// vane_protect_secret and vane_unprotect_secret are the two entry points Go calls.
//
// They exist because a cgo preamble's `static` variables are invisible to cgo itself:
// writing C.g_protect_secret in Go makes cgo emit an external declaration for a symbol
// that only exists inside this translation unit, and the linker leaves it undefined - so
// dlopen fails on the phone with "cannot locate symbol", at library load, before any of
// this code can run. Going through a function in the preamble is what keeps the reference
// internal.
static int vane_protect_secret(const unsigned char *in, int in_len,
                               unsigned char **out, int *out_len) {
    return vane_call_secret_method(g_protect_secret, in, in_len, out, out_len);
}

static int vane_unprotect_secret(const unsigned char *in, int in_len,
                                 unsigned char **out, int *out_len) {
    return vane_call_secret_method(g_unprotect_secret, in, in_len, out, out_len);
}

// vane_throw_utf16 raises a Java exception using UTF-16 NewString so 4-byte UTF-8
// characters (such as flag emojis) never trigger CheckJNI Modified-UTF-8 aborts.
static void vane_throw_utf16(JNIEnv *env, const char *class_name,
                             const jchar *chars, jsize len) {
    if (env == NULL || class_name == NULL) {
        return;
    }
    jclass cls = (*env)->FindClass(env, class_name);
    if (cls == NULL) {
        (*env)->ExceptionClear(env);
        return;
    }
    jstring jmsg = (*env)->NewString(env, chars, len);
    if (jmsg != NULL) {
        jmethodID ctor = (*env)->GetMethodID(env, cls, "<init>", "(Ljava/lang/String;)V");
        if (ctor != NULL) {
            jthrowable exc = (jthrowable)(*env)->NewObject(env, cls, ctor, jmsg);
            if (exc != NULL) {
                (*env)->Throw(env, exc);
                (*env)->DeleteLocalRef(env, exc);
                (*env)->DeleteLocalRef(env, jmsg);
                (*env)->DeleteLocalRef(env, cls);
                return;
            }
        }
        (*env)->ExceptionClear(env);
        (*env)->DeleteLocalRef(env, jmsg);
    }
    (*env)->ThrowNew(env, cls, "");
    (*env)->DeleteLocalRef(env, cls);
}

// vane_new_string_utf16 creates a Java string from UTF-16 code units.
static jstring vane_new_string_utf16(JNIEnv *env, const jchar *chars, jsize len) {
    if (env == NULL) {
        return NULL;
    }
    return (*env)->NewString(env, chars, len);
}
*/
import "C"

import (
	"errors"
	"log"
	"os"
	"unicode/utf16"
	"unsafe"
)

// logger writes to stderr, which Android maps to logcat under the app's tag.
var logger = log.New(os.Stderr, "vane-bridge: ", log.LstdFlags)

// bridge is the singleton the JNI functions drive.
var bridge = defaultBridge

// illegalStateClass is the exception every failed call raises. It is spelled here rather
// than at each call site so a typo cannot turn a real error into a silent one: FindClass
// failing would leave the Kotlin caller with no exception at all.
const illegalStateClass = "java/lang/IllegalStateException"

// goCString returns a C copy of value, to be freed by the C side.
func goCString(value string) *C.char {
	return C.CString(value)
}

// jstringToGo reads a Java string into a Go string.
//
// The copy is made in C and freed here: GetStringUTFChars hands out memory owned by the
// JVM and valid only until the matching release, so the release happens on the same
// thread, inside the same C helper.
func jstringToGo(env *C.JNIEnv, value C.jstring) string {
	cStr := C.vane_copy_jstring(env, value)
	if cStr == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(cStr))
	return C.GoString(cStr)
}

// throwIllegalState reports a failed call to Kotlin using UTF-16 encoding.
func throwIllegalState(env *C.JNIEnv, message string) {
	if env == nil {
		return
	}
	cClass := C.CString(illegalStateClass)
	defer C.free(unsafe.Pointer(cClass))
	encoded := utf16.Encode([]rune(message))
	var ptr *C.jchar
	if len(encoded) > 0 {
		ptr = (*C.jchar)(unsafe.Pointer(&encoded[0]))
	} else {
		var empty C.jchar
		ptr = &empty
	}
	C.vane_throw_utf16(env, cClass, ptr, C.jsize(len(encoded)))
}

func newJavaString(env *C.JNIEnv, value string) C.jstring {
	if env == nil {
		return 0
	}
	encoded := utf16.Encode([]rune(value))
	var ptr *C.jchar
	if len(encoded) > 0 {
		ptr = (*C.jchar)(unsafe.Pointer(&encoded[0]))
	} else {
		var empty C.jchar
		ptr = &empty
	}
	return C.vane_new_string_utf16(env, ptr, C.jsize(len(encoded)))
}

//export JNI_OnLoad
func JNI_OnLoad(vm *C.JavaVM, reserved unsafe.Pointer) C.jint {
	if C.vane_jni_on_load(vm) == 0 {
		logger.Printf("JNI_OnLoad: the NativeBridge callbacks are not reachable")
		return C.JNI_ERR
	}
	return C.JNI_VERSION_1_6
}

//export Java_dev_vane_vpn_NativeBridge_nativeInit
func Java_dev_vane_vpn_NativeBridge_nativeInit(
	env *C.JNIEnv, _ C.jclass, dataDir C.jstring, assetsDir C.jstring,
) {
	// The call blocks for as long as starting the core takes: the store is read, the rule
	// assets are staged and the controller has to bind. Running it on the caller's thread
	// keeps the Binder answer ordered with the requests that follow it, which is worth
	// more than the synchronous wait costs.
	err := bridge.InitWithKeystore(
		jstringToGo(env, dataDir), jstringToGo(env, assetsDir),
		jniProtect, jniResolve, jniProtectSecret, jniUnprotectSecret,
	)
	if err != nil {
		logger.Printf("nativeInit: %v", err)
		throwIllegalState(env, err.Error())
	}
}

// jniProtectSecret seals one blob with the Android Keystore, on the :vpn process.
//
// A failure is returned rather than swallowed: sync refuses to store a credential it
// cannot protect, and an empty answer here would look like success.
func jniProtectSecret(plain []byte) ([]byte, error) {
	return callSecret(plain, true)
}

// jniUnprotectSecret reverses jniProtectSecret.
func jniUnprotectSecret(cipher []byte) ([]byte, error) {
	return callSecret(cipher, false)
}

// callSecret runs one Keystore method and copies its answer into Go memory.
//
// seal picks the direction. The method id is resolved inside C rather than passed from
// here: see vane_protect_secret for why a C.g_* reference is not an option.
func callSecret(input []byte, seal bool) ([]byte, error) {
	if len(input) == 0 {
		return nil, errors.New("vane: refusing to transform an empty secret")
	}

	var out *C.uchar
	var outLen C.int
	var ok C.int
	if seal {
		ok = C.vane_protect_secret(
			(*C.uchar)(unsafe.Pointer(&input[0])), C.int(len(input)), &out, &outLen)
	} else {
		ok = C.vane_unprotect_secret(
			(*C.uchar)(unsafe.Pointer(&input[0])), C.int(len(input)), &out, &outLen)
	}
	if ok == 0 || out == nil || outLen <= 0 {
		return nil, errors.New("vane: the Keystore refused the operation")
	}
	// GoBytes copies before the C buffer is released; freeing first would be a
	// use-after-free and freeing never would leak on every sync save.
	copyOut := C.GoBytes(unsafe.Pointer(out), outLen)
	C.free(unsafe.Pointer(out))
	return copyOut, nil
}

// jniProtect bridges the engine's socket hook to the Java callback.
func jniProtect(fd int) bool {
	return C.vane_protect_fd(C.int(fd)) == 1
}

// jniResolve bridges the engine's package lookup to the Java callback.
func jniResolve(network, srcIP string, srcPort int, dstIP string, dstPort int) string {
	buffer := make([]byte, 256)

	cSrc := goCString(srcIP)
	defer C.free(unsafe.Pointer(cSrc))
	cDst := goCString(dstIP)
	defer C.free(unsafe.Pointer(cDst))

	written := C.vane_resolve_package(
		C.int(protoNumber(network)), cSrc, C.int(srcPort), cDst, C.int(dstPort),
		(*C.char)(unsafe.Pointer(&buffer[0])), C.int(len(buffer)),
	)
	if written == 0 {
		return ""
	}
	return C.GoString((*C.char)(unsafe.Pointer(&buffer[0])))
}

//export Java_dev_vane_vpn_NativeBridge_nativeStartVpn
func Java_dev_vane_vpn_NativeBridge_nativeStartVpn(env *C.JNIEnv, _ C.jclass, fd C.jint) {
	if err := bridge.StartVPN(int(fd)); err != nil {
		logger.Printf("nativeStartVpn: %v", err)
		throwIllegalState(env, err.Error())
	}
}

//export Java_dev_vane_vpn_NativeBridge_nativeStopVpn
func Java_dev_vane_vpn_NativeBridge_nativeStopVpn(env *C.JNIEnv, _ C.jclass) {
	if err := bridge.StopVPN(); err != nil {
		logger.Printf("nativeStopVpn: %v", err)
		throwIllegalState(env, err.Error())
	}
}

//export Java_dev_vane_vpn_NativeBridge_nativeMarkVpnStopped
func Java_dev_vane_vpn_NativeBridge_nativeMarkVpnStopped(env *C.JNIEnv, _ C.jclass, reason C.jstring) {
	if err := bridge.MarkVPNStopped(jstringToGo(env, reason)); err != nil {
		// Not thrown: the service is already tearing the tunnel down, and a pending JNI
		// exception here would only complicate that teardown. The reason is recorded in
		// the bridge and surfaced through nativeLastError.
		logger.Printf("nativeMarkVpnStopped: %v", err)
	}
}

//export Java_dev_vane_vpn_NativeBridge_nativeUpdateNetworks
func Java_dev_vane_vpn_NativeBridge_nativeUpdateNetworks(
	env *C.JNIEnv, _ C.jclass, dnsCSV C.jstring,
) {
	if err := bridge.UpdateNetworks(jstringToGo(env, dnsCSV)); err != nil {
		// A failed DNS push is not fatal: the engine keeps the previous resolvers, which
		// is degraded rather than broken. Throwing would take down a network callback
		// that has to run for the VPN to stay usable.
		logger.Printf("nativeUpdateNetworks: %v", err)
	}
}

//export Java_dev_vane_vpn_NativeBridge_nativeApiEndpoint
func Java_dev_vane_vpn_NativeBridge_nativeApiEndpoint(env *C.JNIEnv, _ C.jclass) C.jstring {
	return newJavaString(env, bridge.APIEndpoint())
}

//export Java_dev_vane_vpn_NativeBridge_nativeApiToken
func Java_dev_vane_vpn_NativeBridge_nativeApiToken(env *C.JNIEnv, _ C.jclass) C.jstring {
	return newJavaString(env, bridge.APIToken())
}

// The receiver and class arguments are unnamed in C, so they carry placeholder names
// here. Two `_` parameters in one signature is not usable: cgo copies the Go names into
// the generated export header, and a C function cannot declare the same parameter twice.
//
//export Java_dev_vane_vpn_NativeBridge_nativeIsVpnRunning
func Java_dev_vane_vpn_NativeBridge_nativeIsVpnRunning(env *C.JNIEnv, cls C.jclass) C.jboolean {
	_ = env
	_ = cls
	if bridge.IsVPNRunning() {
		return C.JNI_TRUE
	}
	return C.JNI_FALSE
}

//export Java_dev_vane_vpn_NativeBridge_nativeLastError
func Java_dev_vane_vpn_NativeBridge_nativeLastError(env *C.JNIEnv, _ C.jclass) C.jstring {
	return newJavaString(env, bridge.LastError())
}

//export Java_dev_vane_vpn_NativeBridge_nativeUnderlyingDns
func Java_dev_vane_vpn_NativeBridge_nativeUnderlyingDns(env *C.JNIEnv, _ C.jclass) C.jstring {
	return newJavaString(env, bridge.UnderlyingDNS())
}

//export Java_dev_vane_vpn_NativeBridge_nativeShutdown
func Java_dev_vane_vpn_NativeBridge_nativeShutdown(env *C.JNIEnv, cls C.jclass) {
	_ = env
	_ = cls
	if err := bridge.Shutdown(); err != nil {
		logger.Printf("nativeShutdown: %v", err)
	}
}
