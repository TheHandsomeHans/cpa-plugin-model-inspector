package main

/*
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

typedef struct { void *ptr; size_t len; } cliproxy_buffer;
typedef int (*cliproxy_host_call_fn)(void*, const char*, const uint8_t*, size_t, cliproxy_buffer*);
typedef void (*cliproxy_host_free_fn)(void*, size_t);
typedef struct { uint32_t abi_version; void *host_ctx; cliproxy_host_call_fn call; cliproxy_host_free_fn free_buffer; } cliproxy_host_api;
typedef int (*cliproxy_plugin_call_fn)(char*, uint8_t*, size_t, cliproxy_buffer*);
typedef void (*cliproxy_plugin_free_fn)(void*, size_t);
typedef void (*cliproxy_plugin_shutdown_fn)(void);
typedef struct { uint32_t abi_version; cliproxy_plugin_call_fn call; cliproxy_plugin_free_fn free_buffer; cliproxy_plugin_shutdown_fn shutdown; } cliproxy_plugin_api;
extern int cliproxyPluginCall(char*, uint8_t*, size_t, cliproxy_buffer*);
extern void cliproxyPluginFree(void*, size_t);
extern void cliproxyPluginShutdown(void);
static cliproxy_host_api stored_host;
static void store_host_api(const cliproxy_host_api *host) { stored_host = *host; }
static void clear_host_api(void) { memset(&stored_host, 0, sizeof(stored_host)); }
static int call_host_api(const char *method, const uint8_t *request, size_t len, cliproxy_buffer *response) {
 if (!stored_host.call) return 1;
 return stored_host.call(stored_host.host_ctx, method, request, len, response);
}
static void free_host_buffer(void *ptr, size_t len) { if (ptr && stored_host.free_buffer) stored_host.free_buffer(ptr, len); }
*/
import "C"

import (
	"encoding/json"
	"errors"
	"sync"
	"unsafe"

	"cpa-model-inspector/internal/hostplugin"
)

const maxBuffer = 32 << 20

var state struct {
	sync.RWMutex
	plugin *hostplugin.Plugin
}

func main() {}

//export cliproxy_plugin_init
func cliproxy_plugin_init(host *C.cliproxy_host_api, plugin *C.cliproxy_plugin_api) C.int {
	if host == nil || plugin == nil || host.abi_version != 1 || host.call == nil || host.free_buffer == nil {
		return 1
	}
	state.Lock()
	defer state.Unlock()
	if state.plugin != nil {
		return 1
	}
	p, err := hostplugin.New(callHost)
	if err != nil {
		return 1
	}
	C.store_host_api(host)
	state.plugin = p
	plugin.abi_version = 1
	plugin.call = C.cliproxy_plugin_call_fn(C.cliproxyPluginCall)
	plugin.free_buffer = C.cliproxy_plugin_free_fn(C.cliproxyPluginFree)
	plugin.shutdown = C.cliproxy_plugin_shutdown_fn(C.cliproxyPluginShutdown)
	return 0
}

//export cliproxyPluginCall
func cliproxyPluginCall(method *C.char, request *C.uint8_t, requestLen C.size_t, out *C.cliproxy_buffer) (rc C.int) {
	if out == nil {
		return 1
	}
	out.ptr = nil
	out.len = 0
	defer func() {
		if recover() != nil {
			out.ptr = nil
			out.len = 0
			rc = 1
		}
	}()
	if method == nil || requestLen > maxBuffer || (requestLen > 0 && request == nil) {
		return 1
	}
	state.RLock()
	defer state.RUnlock()
	if state.plugin == nil {
		return 1
	}
	var data []byte
	if requestLen > 0 {
		data = C.GoBytes(unsafe.Pointer(request), C.int(requestLen))
	}
	result := state.plugin.Handle(C.GoString(method), data)
	if len(result) == 0 || len(result) > maxBuffer {
		return 1
	}
	out.ptr = C.CBytes(result)
	if out.ptr == nil {
		return 1
	}
	out.len = C.size_t(len(result))
	return 0
}

//export cliproxyPluginFree
func cliproxyPluginFree(ptr unsafe.Pointer, length C.size_t) { C.free(ptr); _ = length }

//export cliproxyPluginShutdown
func cliproxyPluginShutdown() {
	// Cancel independent network work before waiting for outstanding ABI calls.
	// Native host callbacks still must finish before the host API is cleared;
	// a stuck host callback cannot safely be force-cancelled. Joining plugin
	// workers does not make unloading the Go c-shared runtime safe: the host
	// must keep the DLL resident (as the reference Windows host does).
	state.RLock()
	if state.plugin != nil {
		state.plugin.CancelReference()
	}
	state.RUnlock()
	state.Lock()
	defer state.Unlock()
	if state.plugin != nil {
		state.plugin.Shutdown()
		state.plugin = nil
	}
	C.clear_host_api()
}

func callHost(method string, payload []byte) (json.RawMessage, error) {
	if method != "host.auth.list" && method != "host.auth.models" {
		return nil, errors.New("host method not allowed")
	}
	cm := C.CString(method)
	if cm == nil {
		return nil, errors.New("allocation failed")
	}
	defer C.free(unsafe.Pointer(cm))
	var req unsafe.Pointer
	if len(payload) > 0 {
		req = C.CBytes(payload)
		if req == nil {
			return nil, errors.New("allocation failed")
		}
		defer C.free(req)
	}
	var out C.cliproxy_buffer
	code := C.call_host_api(cm, (*C.uint8_t)(req), C.size_t(len(payload)), &out)
	// Host owns every returned allocation, even on nonzero return or empty response.
	if out.ptr != nil {
		defer C.free_host_buffer(out.ptr, out.len)
	}
	if code != 0 || out.ptr == nil || out.len == 0 || out.len > maxBuffer {
		return nil, errors.New("host callback failed")
	}
	raw := C.GoBytes(out.ptr, C.int(out.len))
	var env struct {
		OK     bool            `json:"ok"`
		Result json.RawMessage `json:"result"`
	}
	if json.Unmarshal(raw, &env) != nil || !env.OK || len(env.Result) == 0 {
		return nil, errors.New("invalid host response")
	}
	return env.Result, nil
}
