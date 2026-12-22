package main

/*
#cgo LDFLAGS: -framework Security -framework CoreFoundation
#include <Security/Security.h>
static CFMutableDictionaryRef selector(void){
 CFMutableDictionaryRef query=CFDictionaryCreateMutable(NULL,0,&kCFTypeDictionaryKeyCallBacks,&kCFTypeDictionaryValueCallBacks);
 CFDictionarySetValue(query,kSecClass,kSecClassGenericPassword);
 CFDictionarySetValue(query,kSecAttrService,CFSTR("local.jackson.satellite.cushing"));
 CFDictionarySetValue(query,kSecAttrAccount,CFSTR("coinbase-cdp-v1"));
 return query;
}
static void *getItem(void){
 CFMutableDictionaryRef query=selector();
 CFDictionarySetValue(query,kSecReturnData,kCFBooleanTrue);
 CFTypeRef data=NULL;
 OSStatus result=SecItemCopyMatching(query,&data);
 CFRelease(query);
 if(result!=errSecSuccess)return NULL;
 return (void *)data;
}
static OSStatus putItem(int len, void *data){
 CFMutableDictionaryRef q=selector();
 CFDataRef v=CFDataCreate(NULL,data,len);
 CFDictionarySetValue(q,kSecValueData,v);
 OSStatus rc=SecItemAdd(q,NULL);
 if(rc==errSecDuplicateItem){
  CFDictionaryRemoveValue(q,kSecValueData);
  CFMutableDictionaryRef attr=CFDictionaryCreateMutable(NULL,0,&kCFTypeDictionaryKeyCallBacks,&kCFTypeDictionaryValueCallBacks);
  CFDictionarySetValue(attr,kSecValueData,v);rc=SecItemUpdate(q,attr);CFRelease(attr);
 }
 CFRelease(v);CFRelease(q);return rc;
}
static OSStatus deleteItem(void){
 CFMutableDictionaryRef q=selector();OSStatus result=SecItemDelete(q);
 CFRelease(q);return result==errSecItemNotFound ? errSecSuccess : result;
}
static void releaseItem(void *data){CFRelease(data);}
static int dataSize(void *data){return (int)CFDataGetLength(data);}
static void *dataBytes(void *data){return (void *)CFDataGetBytePtr(data);}
*/
import "C"
import (
	"os/exec"
	"unsafe"
)

func hide(c *exec.Cmd) {}
func vaultRead(dir string) ([]byte, error) {
	ptr := C.getItem()
	if ptr == nil {
		return nil, errVault
	}
	defer C.releaseItem(ptr)
	return C.GoBytes(C.dataBytes(ptr), C.dataSize(ptr)), nil
}
func vaultWrite(dir string, data []byte) error {
	if len(data) == 0 || C.putItem(C.int(len(data)), unsafe.Pointer(&data[0])) != 0 {
		return errVault
	}
	return nil
}
func vaultDelete(dir string) error {
	if C.deleteItem() != 0 {
		return errVault
	}
	return nil
}
