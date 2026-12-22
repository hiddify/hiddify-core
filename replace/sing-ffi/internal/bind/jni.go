package bind

import (
	"bytes"
	"fmt"
	"strings"
)

func (m *module) jniSource() []byte {
	var b bytes.Buffer
	pkg := strings.ReplaceAll(m.javaPackage, ".", "/")
	prefix := "Java_" + strings.NewReplacer("_", "_1", "/", "_").Replace(pkg) + "_Native_"
	b.WriteString("package main\n\n/*\n#include <jni.h>\n")
	b.Write(bytes.TrimPrefix(m.header(), []byte("#pragma once\n")))
	fmt.Fprintf(&b, `
static jbyteArray bytes(JNIEnv *env, void *ptr, size_t size) {
    jbyteArray data = (*env)->NewByteArray(env, size);
    if (data && size) (*env)->SetByteArrayRegion(env, data, 0, size, ptr);
    return data;
}

JNIEXPORT jbyteArray JNICALL %[2]scall(JNIEnv *env, jobject self, jint index, jbyteArray input) {
    jsize size = (*env)->GetArrayLength(env, input);
    jbyte *data = size ? (*env)->GetByteArrayElements(env, input, NULL) : NULL;
    if (size && !data) return NULL;
    %[1]sResult result;
    switch (index) {
`, m.name, prefix)
	for i, f := range m.functions {
		if f.async {
			continue
		}
		fmt.Fprintf(&b, "    case %d: result = ffi_%s_%s(data, size); break;\n", i, m.name, f.symbol())
	}
	fmt.Fprintf(&b, `    default:
        if (data) (*env)->ReleaseByteArrayElements(env, input, data, JNI_ABORT);
        (*env)->ThrowNew(env, (*env)->FindClass(env, "java/lang/IllegalArgumentException"), "unknown function");
        return NULL;
    }
    if (data) (*env)->ReleaseByteArrayElements(env, input, data, JNI_ABORT);
    jbyteArray output = bytes(env, result.data, result.size);
    ffi_%s_free(result.data);
    if (!output || !result.failed) return output;
    jclass cls = (*env)->GetObjectClass(env, self);
    jmethodID error = (*env)->GetMethodID(env, cls, "error", "(I[B)Ljava/lang/Throwable;");
    if (error) {
        jthrowable cause = (*env)->CallObjectMethod(env, self, error, result.failed, output);
        if (!(*env)->ExceptionCheck(env)) (*env)->Throw(env, cause);
    }
    return NULL;
}
`, m.name)
	if m.hasAsync() {
		fmt.Fprintf(&b, `
JNIEXPORT jlong JNICALL %[2]screate(JNIEnv *env, jobject self) {
    return ffi_%[1]s_context_create();
}

JNIEXPORT void JNICALL %[2]scancel(JNIEnv *env, jobject self, jlong handle) {
    ffi_%[1]s_context_cancel(handle);
}

JNIEXPORT void JNICALL %[2]srelease(JNIEnv *env, jobject self, jlong handle) {
    ffi_%[1]s_context_release(handle);
}
`, m.name, prefix)
	}
	if m.hasObjects() {
		fmt.Fprintf(&b, `
JNIEXPORT jlong JNICALL %[2]sretainObject(JNIEnv *env, jobject self, jlong handle) {
    return ffi_%[1]s_object_retain(handle);
}

JNIEXPORT void JNICALL %[2]sreleaseObject(JNIEnv *env, jobject self, jlong handle) {
    ffi_%[1]s_object_release(handle);
}
`, m.name, prefix)
	}
	if m.hasAsync() || m.hasCallbacks() {
		b.WriteString(`
static JavaVM *jvm;

#ifdef _WIN32
#include <windows.h>
static DWORD attached;
static void WINAPI detach(void *env) { (*jvm)->DetachCurrentThread(jvm); }
static int track(void) { return (attached = FlsAlloc(detach)) != FLS_OUT_OF_INDEXES; }
static void mark(JNIEnv *env) { FlsSetValue(attached, env); }
#else
#include <pthread.h>
static pthread_key_t attached;
static void detach(void *env) { (*jvm)->DetachCurrentThread(jvm); }
static int track(void) { return pthread_key_create(&attached, detach) == 0; }
static void mark(JNIEnv *env) { pthread_setspecific(attached, env); }
#endif

static JNIEnv *attach(void) {
    JNIEnv *env;
    jint status = (*jvm)->GetEnv(jvm, (void **)&env, JNI_VERSION_1_6);
    if (status == JNI_OK) return env;
    if (status != JNI_EDETACHED) return NULL;
    if ((*jvm)->AttachCurrentThreadAsDaemon(jvm, (void *)&env, NULL) != JNI_OK) return NULL;
    mark(env);
    return env;
}
`)
		if m.hasAsync() {
			b.WriteString("static jmethodID complete;\n")
		}
		if m.hasCallbacks() {
			b.WriteString("static jmethodID call;\n")
		}
		if m.hasAsyncCallbacks() {
			b.WriteString("static jobject native;\nstatic jmethodID cancelCallback;\n")
		}
		fmt.Fprintf(&b, `
JNIEXPORT jboolean JNICALL %sinitialize(JNIEnv *env, jobject self) {
    if ((*env)->GetJavaVM(env, &jvm) != JNI_OK || !track()) return JNI_FALSE;
`, prefix)
		if m.hasAsync() {
			fmt.Fprintf(&b, `    jclass completion = (*env)->FindClass(env, "%s/Completion");
    if (!completion) return JNI_FALSE;
    complete = (*env)->GetMethodID(env, completion, "complete", "(I[B)V");
    if (!complete) return JNI_FALSE;
`, pkg)
		}
		if m.hasCallbacks() {
			fmt.Fprintf(&b, `    jclass callback = (*env)->FindClass(env, "%s/_Callback");
    if (!callback) return JNI_FALSE;
    call = (*env)->GetMethodID(env, callback, "call", "(I[B)[B");
    if (!call) return JNI_FALSE;
`, pkg)
		}
		if m.hasAsyncCallbacks() {
			b.WriteString(`    native = (*env)->NewGlobalRef(env, self);
    if (!native) return JNI_FALSE;
    jclass nativeClass = (*env)->GetObjectClass(env, self);
    if (!nativeClass) return JNI_FALSE;
    cancelCallback = (*env)->GetMethodID(env, nativeClass, "cancelCallback", "(J)V");
    if (!cancelCallback) return JNI_FALSE;
`)
		}
		b.WriteString("    return JNI_TRUE;\n}\n")
	}
	if m.hasCallbacks() {
		fmt.Fprintf(&b, `
static void dispatch(uintptr_t user, int32_t method, void *data, size_t size, %[1]sResult *out) {
    jobject callback = (jobject)user;
    JNIEnv *env = attach();
    if (!env) {
        if (out) out->failed = 1;
        return;
    }
    if (method == -1) {
        (*env)->DeleteGlobalRef(env, callback);
    }`, m.name)
		if m.hasAsyncCallbacks() {
			b.WriteString(` else if (method == -2) {
        if (data && size == 8) {
            const uint8_t *p = (const uint8_t *)data;
            uint64_t id = (uint64_t)p[0] | ((uint64_t)p[1] << 8) | ((uint64_t)p[2] << 16) | ((uint64_t)p[3] << 24) |
                ((uint64_t)p[4] << 32) | ((uint64_t)p[5] << 40) | ((uint64_t)p[6] << 48) | ((uint64_t)p[7] << 56);
            (*env)->CallVoidMethod(env, native, cancelCallback, (jlong)id);
            if ((*env)->ExceptionCheck(env)) (*env)->ExceptionClear(env);
        }
    }`)
		}
		fmt.Fprintf(&b, ` else {
        jbyteArray input = bytes(env, data, size);
        jbyteArray output = NULL;
        if (input) {
            output = (*env)->CallObjectMethod(env, callback, call, method, input);
            (*env)->DeleteLocalRef(env, input);
        }
        if ((*env)->ExceptionCheck(env)) {
            (*env)->ExceptionClear(env);
            output = NULL;
        }
        jsize length = output ? (*env)->GetArrayLength(env, output) : 0;
        if (length) {
            jbyte code;
            (*env)->GetByteArrayRegion(env, output, 0, 1, &code);
            out->failed = code;
            out->size = length - 1;
            if (out->size) {
                out->data = ffi_%[1]s_alloc(out->size);
                (*env)->GetByteArrayRegion(env, output, 1, out->size, out->data);
            }
        } else {
            out->failed = 1;
        }
        if (output) (*env)->DeleteLocalRef(env, output);
    }
}

JNIEXPORT jlong JNICALL %[2]screateCallback(JNIEnv *env, jobject self, jobject callback) {
    jobject retained = (*env)->NewGlobalRef(env, callback);
    if (!retained) return 0;
    return ffi_%[1]s_callback_create((uintptr_t)retained, dispatch);
}

JNIEXPORT void JNICALL %[2]sreleaseCallback(JNIEnv *env, jobject self, jlong token) {
    ffi_%[1]s_callback_release(token);
}
`, m.name, prefix)
		if m.hasAsyncCallbacks() {
			fmt.Fprintf(&b, `
JNIEXPORT jboolean JNICALL %[2]scompleteCallback(JNIEnv *env, jobject self, jlong id, jbyteArray data, jint failed) {
    jsize size = data ? (*env)->GetArrayLength(env, data) : 0;
    jbyte *ptr = size ? (*env)->GetByteArrayElements(env, data, NULL) : NULL;
    if (size && !ptr) return JNI_FALSE;
    int32_t accepted = ffi_%[1]s_callback_complete((uint64_t)id, ptr, size, failed);
    if (ptr) (*env)->ReleaseByteArrayElements(env, data, ptr, JNI_ABORT);
    return accepted ? JNI_TRUE : JNI_FALSE;
}
`, m.name, prefix)
		}
	}
	if m.hasAsync() {
		fmt.Fprintf(&b, `
static void finish(uintptr_t user, %[1]sResult result) {
    jobject callback = (jobject)user;
    JNIEnv *env = attach();
    if (!env) {
        ffi_%[1]s_free(result.data);
        return;
    }
    jbyteArray output = bytes(env, result.data, result.size);
    ffi_%[1]s_free(result.data);
    if (output) {
        (*env)->CallVoidMethod(env, callback, complete, result.failed, output);
        (*env)->DeleteLocalRef(env, output);
    }
    (*env)->DeleteGlobalRef(env, callback);
    if ((*env)->ExceptionCheck(env)) (*env)->ExceptionDescribe(env);
}

JNIEXPORT void JNICALL %[2]sstart(JNIEnv *env, jobject self, jint index, jlong handle, jbyteArray input, jobject callback) {
    jsize size = (*env)->GetArrayLength(env, input);
    jbyte *data = size ? (*env)->GetByteArrayElements(env, input, NULL) : NULL;
    if (size && !data) return;
    jobject retained = (*env)->NewGlobalRef(env, callback);
    if (retained) {
        switch (index) {
`, m.name, prefix)
		for i, f := range m.functions {
			if f.async {
				fmt.Fprintf(&b, "        case %d: ffi_%s_%s(handle, data, size, (uintptr_t)retained, finish); break;\n", i, m.name, f.symbol())
			}
		}
		b.WriteString(`        default:
            (*env)->DeleteGlobalRef(env, retained);
            (*env)->ThrowNew(env, (*env)->FindClass(env, "java/lang/IllegalArgumentException"), "unknown function");
        }
    }
    if (data) (*env)->ReleaseByteArrayElements(env, input, data, JNI_ABORT);
}
`)
	}
	b.WriteString("*/\nimport \"C\"\n")
	return b.Bytes()
}
