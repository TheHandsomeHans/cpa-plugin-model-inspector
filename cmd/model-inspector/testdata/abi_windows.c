#include <windows.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

typedef struct { void *ptr; size_t len; } buffer;
typedef int (*host_call)(void*,const char*,const uint8_t*,size_t,buffer*);
typedef void (*free_fn)(void*,size_t);
typedef struct { uint32_t abi_version; void *ctx; host_call call; free_fn free_buffer; } host_api;
typedef int (*plugin_call)(char*,uint8_t*,size_t,buffer*);
typedef struct { uint32_t abi_version; plugin_call call; free_fn free_buffer; void (*shutdown)(void); } plugin_api;
typedef int (*init_fn)(host_api*,plugin_api*);
static int allocations, frees, fail;
static int callback(void *ctx,const char *method,const uint8_t *req,size_t len,buffer *out) {
 (void)ctx; (void)req; (void)len;
 const char *result;
 if (strcmp(method,"host.auth.models")==0) result="{\"ok\":true,\"result\":{\"credentials\":[{\"id\":\"private-id\",\"auth_index\":\"private-index\",\"provider\":\"openai\",\"models\":[\"gpt-4\"]}]}}";
 else if (strcmp(method,"host.auth.list")==0) result="{\"ok\":true,\"result\":{\"files\":[{\"id\":\"private-id\",\"auth_index\":\"private-index\",\"account_type\":\"oauth\"}]}}";
 else return 1;
 out->len=strlen(result); out->ptr=malloc(out->len); if (!out->ptr) return 1;
 memcpy(out->ptr,result,out->len); allocations++; return fail ? 1 : 0;
}
static void free_host(void *ptr,size_t len) { (void)len; frees++; free(ptr); }
static int call(plugin_api *p,char *method,const char *input,const char *expected) {
 buffer out={0}; int rc=p->call(method,(uint8_t*)input,strlen(input),&out);
 if (rc || !out.ptr || !out.len) { if(out.ptr) p->free_buffer(out.ptr,out.len); return 0; }
 char *s=malloc(out.len+1); if(!s) return 0;
 memcpy(s,out.ptr,out.len); s[out.len]=0;
 int ok=strstr(s,expected)!=NULL; free(s); p->free_buffer(out.ptr,out.len); return ok;
}
int main(int argc,char **argv) {
 if(argc!=2) return 1;
 HMODULE dll=LoadLibraryA(argv[1]); if(!dll) { fprintf(stderr,"LoadLibrary failed: %lu\n",GetLastError()); return 2; }
 init_fn init=(init_fn)GetProcAddress(dll,"cliproxy_plugin_init"); if(!init) return 3;
 host_api host={1,NULL,callback,free_host}; plugin_api p={0};
 if(init(&host,&p) || p.abi_version!=1 || !p.call || !p.free_buffer || !p.shutdown) return 4;
 if(!call(&p,"plugin.register","{}","management_api")) return 5;
 if(!call(&p,"management.register","{}","/v0/management/model-inspector/reference")) return 9;
 const char *bad_ref="{\"Method\":\"POST\",\"Path\":\"/v0/management/model-inspector/reference\",\"Headers\":{\"Content-Type\":[\"application/json\"]},\"Body\":\"e30=\"}";
 if(!call(&p,"management.handle",bad_ref,"400")) return 10;
 const char *req="{\"Method\":\"GET\",\"Path\":\"/v0/management/model-inspector/inventory\"}";
 if(!call(&p,"management.handle",req,"200") || allocations!=2 || frees!=2) return 6;
 fail=1;
 if(!call(&p,"management.handle",req,"502") || allocations!=3 || frees!=3) return 7;
 if(!call(&p,"plugin.quiesce","{}","true")) return 8;
 p.shutdown();
 /* Go c-shared runtimes must remain resident until process exit. */
 return 0;
}
