// A Vulkan layer for Path of Exile 2 alone: it passes every call through, takes the game's
// wl_display from vkCreateWaylandSurfaceKHR so watch.c can follow the game's input, notes a game
// drawing through X11 (vkCreateXlibSurfaceKHR, vkCreateXcbSurfaceKHR) so Divvy runs in X11 mode
// for it, takes the game's size from vkCreateSwapchainKHR, and lets watch.c catch up on each
// vkQueuePresentKHR.
#define _GNU_SOURCE
#define VK_USE_PLATFORM_WAYLAND_KHR
#include <fcntl.h>
#include <pthread.h>
#include <stdbool.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

#include <vulkan/vk_layer.h>
#include <vulkan/vulkan.h>

#include "watch.h"

#define DL_EXPORT __attribute__((visibility("default")))

// vkCreateXlibSurfaceKHR and vkCreateXcbSurfaceKHR, without the X11 headers their create infos
// need: the layer only passes the info on.
typedef VkResult(VKAPI_PTR *dl_create_x11_surface)(VkInstance, const void *,
	const VkAllocationCallbacks *, VkSurfaceKHR *);

struct instance {
	VkInstance handle;
	PFN_vkGetInstanceProcAddr gipa;
	PFN_vkDestroyInstance destroy;
	PFN_vkCreateWaylandSurfaceKHR create_wayland_surface;
	dl_create_x11_surface create_xlib_surface, create_xcb_surface;
	PFN_vkDestroySurfaceKHR destroy_surface;
	struct instance *next;
};

struct device {
	// The loader's dispatch table pointer, shared by the device and its queues.
	void *key;
	PFN_vkGetDeviceProcAddr gdpa;
	PFN_vkDestroyDevice destroy;
	PFN_vkQueuePresentKHR present;
	PFN_vkCreateSwapchainKHR create_swapchain;
	struct device *next;
};

static pthread_mutex_t lock = PTHREAD_MUTEX_INITIALIZER;
static struct instance *instances;
static struct device *devices;
// The game's Wayland surfaces on the display the watch follows: it may make a new one before it
// destroys the old.
#define DL_MAX_SURFACES 8
static struct wl_display *watched_display;
static VkSurfaceKHR surfaces[DL_MAX_SURFACES];
static size_t surface_count;

static bool is_watched(VkSurfaceKHR surface)
{
	for (size_t n = 0; n < surface_count; n++)
		if (surfaces[n] == surface)
			return true;
	return false;
}

static struct instance *find_instance(VkInstance handle)
{
	pthread_mutex_lock(&lock);
	struct instance *i = instances;
	while (i && i->handle != handle)
		i = i->next;
	pthread_mutex_unlock(&lock);
	return i;
}

static void *dispatch_key(const void *handle) { return *(void *const *)handle; }

static struct device *find_device(const void *handle)
{
	void *key = dispatch_key(handle);
	pthread_mutex_lock(&lock);
	struct device *d = devices;
	while (d && d->key != key)
		d = d->next;
	pthread_mutex_unlock(&lock);
	return d;
}

static VKAPI_ATTR VkResult VKAPI_CALL dl_CreateInstance(const VkInstanceCreateInfo *info,
							const VkAllocationCallbacks *alloc, VkInstance *out)
{
	VkLayerInstanceCreateInfo *link = (VkLayerInstanceCreateInfo *)info->pNext;
	while (link && !(link->sType == VK_STRUCTURE_TYPE_LOADER_INSTANCE_CREATE_INFO && link->function == VK_LAYER_LINK_INFO))
		link = (VkLayerInstanceCreateInfo *)link->pNext;
	if (!link)
		return VK_ERROR_INITIALIZATION_FAILED;
	PFN_vkGetInstanceProcAddr gipa = link->u.pLayerInfo->pfnNextGetInstanceProcAddr;
	link->u.pLayerInfo = link->u.pLayerInfo->pNext;
	PFN_vkCreateInstance create = (PFN_vkCreateInstance)gipa(VK_NULL_HANDLE, "vkCreateInstance");
	VkResult res = create(info, alloc, out);
	if (res != VK_SUCCESS)
		return res;
	struct instance *i = calloc(1, sizeof(*i));
	if (!i)
		return VK_SUCCESS;
	i->handle = *out;
	i->gipa = gipa;
	i->destroy = (PFN_vkDestroyInstance)gipa(*out, "vkDestroyInstance");
	i->create_wayland_surface = (PFN_vkCreateWaylandSurfaceKHR)gipa(*out, "vkCreateWaylandSurfaceKHR");
	i->create_xlib_surface = (dl_create_x11_surface)gipa(*out, "vkCreateXlibSurfaceKHR");
	i->create_xcb_surface = (dl_create_x11_surface)gipa(*out, "vkCreateXcbSurfaceKHR");
	i->destroy_surface = (PFN_vkDestroySurfaceKHR)gipa(*out, "vkDestroySurfaceKHR");
	pthread_mutex_lock(&lock);
	i->next = instances;
	instances = i;
	pthread_mutex_unlock(&lock);
	return VK_SUCCESS;
}

static VKAPI_ATTR void VKAPI_CALL dl_DestroyInstance(VkInstance handle, const VkAllocationCallbacks *alloc)
{
	pthread_mutex_lock(&lock);
	struct instance **p = &instances, *i = NULL;
	while (*p && (*p)->handle != handle)
		p = &(*p)->next;
	if (*p) {
		i = *p;
		*p = i->next;
	}
	pthread_mutex_unlock(&lock);
	if (i) {
		i->destroy(handle, alloc);
		free(i);
	}
}

static VKAPI_ATTR VkResult VKAPI_CALL dl_CreateWaylandSurfaceKHR(VkInstance handle,
									const VkWaylandSurfaceCreateInfoKHR *info,
									const VkAllocationCallbacks *alloc, VkSurfaceKHR *out)
{
	struct instance *i = find_instance(handle);
	if (!i || !i->create_wayland_surface)
		return VK_ERROR_EXTENSION_NOT_PRESENT;
	VkResult res = i->create_wayland_surface(handle, info, alloc, out);
	if (res != VK_SUCCESS)
		return res;
	pthread_mutex_lock(&lock);
	if (!watched_display && dl_watch_start(info->display))
		watched_display = info->display;
	if (watched_display == info->display && surface_count < DL_MAX_SURFACES)
		surfaces[surface_count++] = *out;
	pthread_mutex_unlock(&lock);
	return res;
}

static VKAPI_ATTR VkResult VKAPI_CALL dl_CreateXlibSurfaceKHR(VkInstance handle, const void *info,
	const VkAllocationCallbacks *alloc, VkSurfaceKHR *out)
{
	struct instance *i = find_instance(handle);
	if (!i || !i->create_xlib_surface)
		return VK_ERROR_EXTENSION_NOT_PRESENT;
	VkResult res = i->create_xlib_surface(handle, info, alloc, out);
	if (res == VK_SUCCESS)
		dl_watch_x11();
	return res;
}

static VKAPI_ATTR VkResult VKAPI_CALL dl_CreateXcbSurfaceKHR(VkInstance handle, const void *info,
	const VkAllocationCallbacks *alloc, VkSurfaceKHR *out)
{
	struct instance *i = find_instance(handle);
	if (!i || !i->create_xcb_surface)
		return VK_ERROR_EXTENSION_NOT_PRESENT;
	VkResult res = i->create_xcb_surface(handle, info, alloc, out);
	if (res == VK_SUCCESS)
		dl_watch_x11();
	return res;
}

static VKAPI_ATTR void VKAPI_CALL dl_DestroySurfaceKHR(VkInstance handle, VkSurfaceKHR surface,
							const VkAllocationCallbacks *alloc)
{
	pthread_mutex_lock(&lock);
	bool stop = false;
	for (size_t n = 0; surface != VK_NULL_HANDLE && n < surface_count; n++) {
		if (surfaces[n] != surface)
			continue;
		surfaces[n] = surfaces[--surface_count];
		stop = surface_count == 0;
		if (stop)
			watched_display = NULL;
		break;
	}
	pthread_mutex_unlock(&lock);
	// Stopped while the surface, and so its display, still exist.
	if (stop)
		dl_watch_stop();
	struct instance *i = find_instance(handle);
	if (i && i->destroy_surface)
		i->destroy_surface(handle, surface, alloc);
}

static VKAPI_ATTR VkResult VKAPI_CALL dl_CreateDevice(VkPhysicalDevice physical, const VkDeviceCreateInfo *info,
							const VkAllocationCallbacks *alloc, VkDevice *out)
{
	VkLayerDeviceCreateInfo *link = (VkLayerDeviceCreateInfo *)info->pNext;
	while (link && !(link->sType == VK_STRUCTURE_TYPE_LOADER_DEVICE_CREATE_INFO && link->function == VK_LAYER_LINK_INFO))
		link = (VkLayerDeviceCreateInfo *)link->pNext;
	if (!link)
		return VK_ERROR_INITIALIZATION_FAILED;
	PFN_vkGetInstanceProcAddr gipa = link->u.pLayerInfo->pfnNextGetInstanceProcAddr;
	PFN_vkGetDeviceProcAddr gdpa = link->u.pLayerInfo->pfnNextGetDeviceProcAddr;
	link->u.pLayerInfo = link->u.pLayerInfo->pNext;
	PFN_vkCreateDevice create = (PFN_vkCreateDevice)gipa(VK_NULL_HANDLE, "vkCreateDevice");
	VkResult res = create(physical, info, alloc, out);
	if (res != VK_SUCCESS)
		return res;
	struct device *d = calloc(1, sizeof(*d));
	if (!d)
		return VK_SUCCESS;
	d->key = dispatch_key(*out);
	d->gdpa = gdpa;
	d->destroy = (PFN_vkDestroyDevice)gdpa(*out, "vkDestroyDevice");
	d->present = (PFN_vkQueuePresentKHR)gdpa(*out, "vkQueuePresentKHR");
	d->create_swapchain = (PFN_vkCreateSwapchainKHR)gdpa(*out, "vkCreateSwapchainKHR");
	pthread_mutex_lock(&lock);
	d->next = devices;
	devices = d;
	pthread_mutex_unlock(&lock);
	return VK_SUCCESS;
}

static VKAPI_ATTR void VKAPI_CALL dl_DestroyDevice(VkDevice handle, const VkAllocationCallbacks *alloc)
{
	pthread_mutex_lock(&lock);
	void *key = dispatch_key(handle);
	struct device **p = &devices, *d = NULL;
	while (*p && (*p)->key != key)
		p = &(*p)->next;
	if (*p) {
		d = *p;
		*p = d->next;
	}
	pthread_mutex_unlock(&lock);
	if (d) {
		d->destroy(handle, alloc);
		free(d);
	}
}

static VKAPI_ATTR VkResult VKAPI_CALL dl_QueuePresentKHR(VkQueue queue, const VkPresentInfoKHR *info)
{
	dl_watch_pump();
	struct device *d = find_device(queue);
	return d && d->present ? d->present(queue, info) : VK_ERROR_DEVICE_LOST;
}

static VKAPI_ATTR VkResult VKAPI_CALL dl_CreateSwapchainKHR(VkDevice handle, const VkSwapchainCreateInfoKHR *info,
								const VkAllocationCallbacks *alloc, VkSwapchainKHR *out)
{
	struct device *d = find_device(handle);
	if (!d || !d->create_swapchain)
		return VK_ERROR_INITIALIZATION_FAILED;
	VkResult res = d->create_swapchain(handle, info, alloc, out);
	pthread_mutex_lock(&lock);
	bool game = is_watched(info->surface);
	pthread_mutex_unlock(&lock);
	if (res == VK_SUCCESS && game)
		dl_watch_extent(info->imageExtent.width, info->imageExtent.height);
	return res;
}

static VKAPI_ATTR PFN_vkVoidFunction VKAPI_CALL dl_GetDeviceProcAddr(VkDevice handle, const char *name)
{
	if (!strcmp(name, "vkGetDeviceProcAddr"))
		return (PFN_vkVoidFunction)dl_GetDeviceProcAddr;
	if (!strcmp(name, "vkDestroyDevice"))
		return (PFN_vkVoidFunction)dl_DestroyDevice;
	struct device *d = find_device(handle);
	if (!d)
		return NULL;
	if (!strcmp(name, "vkQueuePresentKHR"))
		return d->present ? (PFN_vkVoidFunction)dl_QueuePresentKHR : NULL;
	if (!strcmp(name, "vkCreateSwapchainKHR"))
		return d->create_swapchain ? (PFN_vkVoidFunction)dl_CreateSwapchainKHR : NULL;
	return d->gdpa(handle, name);
}

static VKAPI_ATTR PFN_vkVoidFunction VKAPI_CALL dl_GetInstanceProcAddr(VkInstance handle, const char *name)
{
	if (!strcmp(name, "vkGetInstanceProcAddr"))
		return (PFN_vkVoidFunction)dl_GetInstanceProcAddr;
	if (!strcmp(name, "vkCreateInstance"))
		return (PFN_vkVoidFunction)dl_CreateInstance;
	if (!strcmp(name, "vkDestroyInstance"))
		return (PFN_vkVoidFunction)dl_DestroyInstance;
	if (!strcmp(name, "vkCreateDevice"))
		return (PFN_vkVoidFunction)dl_CreateDevice;
	if (!strcmp(name, "vkGetDeviceProcAddr"))
		return (PFN_vkVoidFunction)dl_GetDeviceProcAddr;
	if (!strcmp(name, "vkDestroyDevice"))
		return (PFN_vkVoidFunction)dl_DestroyDevice;
	if (!strcmp(name, "vkQueuePresentKHR"))
		return (PFN_vkVoidFunction)dl_QueuePresentKHR;
	if (!strcmp(name, "vkCreateSwapchainKHR"))
		return (PFN_vkVoidFunction)dl_CreateSwapchainKHR;
	struct instance *i = find_instance(handle);
	if (!i)
		return NULL;
	// Offered only where the next layer has them, so the app still sees what is enabled.
	if (!strcmp(name, "vkCreateWaylandSurfaceKHR"))
		return i->create_wayland_surface ? (PFN_vkVoidFunction)dl_CreateWaylandSurfaceKHR : NULL;
	if (!strcmp(name, "vkCreateXlibSurfaceKHR"))
		return i->create_xlib_surface ? (PFN_vkVoidFunction)dl_CreateXlibSurfaceKHR : NULL;
	if (!strcmp(name, "vkCreateXcbSurfaceKHR"))
		return i->create_xcb_surface ? (PFN_vkVoidFunction)dl_CreateXcbSurfaceKHR : NULL;
	if (!strcmp(name, "vkDestroySurfaceKHR"))
		return i->destroy_surface ? (PFN_vkVoidFunction)dl_DestroySurfaceKHR : NULL;
	return i->gipa(handle, name);
}

#define DL_POE2_STEAM_ID "2694490"

// Under Proton every game runs the same wine binary, so the game is told apart by its Steam app
// id, or outside Steam by its install folder on the command line.
static bool in_poe2(void)
{
	const char *id = getenv("SteamGameId");
	if (id && strcmp(id, DL_POE2_STEAM_ID) == 0)
		return true;
	int fd = open("/proc/self/cmdline", O_RDONLY | O_CLOEXEC);
	if (fd < 0)
		return false;
	char cmdline[8192];
	ssize_t n = read(fd, cmdline, sizeof(cmdline) - 1);
	close(fd);
	if (n <= 0)
		return false;
	cmdline[n] = 0;
	for (char *arg = cmdline; arg < cmdline + n; arg += strlen(arg) + 1)
		if (strstr(arg, "Path of Exile 2"))
			return true;
	return false;
}

// The loader leaves a layer that fails to negotiate out of the app's call chain altogether.
DL_EXPORT VKAPI_ATTR VkResult VKAPI_CALL vkNegotiateLoaderLayerInterfaceVersion(VkNegotiateLayerInterface *v)
{
	if (v->loaderLayerInterfaceVersion < 2 || !in_poe2())
		return VK_ERROR_INITIALIZATION_FAILED;
	v->loaderLayerInterfaceVersion = 2;
	v->pfnGetInstanceProcAddr = dl_GetInstanceProcAddr;
	v->pfnGetDeviceProcAddr = dl_GetDeviceProcAddr;
	v->pfnGetPhysicalDeviceProcAddr = NULL;
	return VK_SUCCESS;
}
