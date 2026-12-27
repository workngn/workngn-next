//go:build darwin && cgo && workngn_draft

package publish

/*
#cgo LDFLAGS: -framework Security -framework CoreFoundation
#include <Security/Security.h>
#include <CoreFoundation/CoreFoundation.h>
#include <libproc.h>
#include <string.h>
#include <stdlib.h>
#include <unistd.h>

// Verify the running process as well as its static signature. Checking only
// the process name, a path on disk or the existence of a signature is unsafe.
static int verified(int pid, const char *expected, const char *rule) {
 char path[PROC_PIDPATHINFO_MAXSIZE];
 if (proc_pidpath(pid, path, sizeof(path)) <= 0 || strcmp(expected,path)) return 0;
 int ok = 0;
 CFNumberRef number = CFNumberCreate(NULL,kCFNumberIntType,&pid);
 CFStringRef text = CFStringCreateWithCString(NULL,rule,kCFStringEncodingUTF8);
 CFDictionaryRef attrs = NULL;
 SecCodeRef code = NULL;
 SecStaticCodeRef file = NULL;
 SecRequirementRef req = NULL;
 if (!number || !text) goto done;
 const void *keys[] = {kSecGuestAttributePid};
 const void *values[] = {number};
 attrs = CFDictionaryCreate(NULL,keys,values,1,&kCFTypeDictionaryKeyCallBacks,&kCFTypeDictionaryValueCallBacks);
 if (attrs && SecRequirementCreateWithString(text,0,&req)==errSecSuccess &&
     SecCodeCopyGuestWithAttributes(NULL,attrs,0,&code)==errSecSuccess &&
     SecCodeCheckValidity(code,0,req)==errSecSuccess &&
     SecCodeCopyStaticCode(code,0,&file)==errSecSuccess &&
     SecStaticCodeCheckValidity(file,kSecCSStrictValidate|kSecCSCheckAllArchitectures,req)==errSecSuccess) ok=1;
 done:
 if (req) CFRelease(req);
 if (file) CFRelease(file);
 if (code) CFRelease(code);
 if (attrs) CFRelease(attrs);
 if (text) CFRelease(text);
 if (number) CFRelease(number);
 return ok;
}
*/
import "C"
import "unsafe"

func signedProcess(pid int, path, rule string) bool {
	p, r := C.CString(path), C.CString(rule)
	defer C.free(unsafe.Pointer(p))
	defer C.free(unsafe.Pointer(r))
	return C.verified(C.int(pid), p, r) == 1
}
