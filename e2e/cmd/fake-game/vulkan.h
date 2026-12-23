// Vulkan presentation for fake-game's native Wayland window (--vulkan): the window is cleared to
// its color through a swapchain on every frame, so a Vulkan layer loads and runs in it as in the
// real game. Divvy's layer takes the wl_display from vkCreateWaylandSurfaceKHR and catches up on
// the game's input objects on each vkQueuePresentKHR.
#ifndef FG_VULKAN_H
#define FG_VULKAN_H

#define VK_USE_PLATFORM_WAYLAND_KHR
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include <vulkan/vulkan.h>
#include <wayland-client.h>

#define FG_VK_MAX_IMAGES 8

typedef struct {
	VkInstance instance;
	VkSurfaceKHR surface;
	VkPhysicalDevice gpu;
	uint32_t family;
	VkDevice device;
	VkQueue queue;
	VkCommandPool pool;
	VkCommandBuffer cmd;
	VkFence fence;
	VkSemaphore acquired;
	VkSemaphore rendered[FG_VK_MAX_IMAGES];
	VkSwapchainKHR swapchain;
	VkImage images[FG_VK_MAX_IMAGES];
	uint32_t image_count;
	VkFormat format;
	VkPresentModeKHR mode;
	uint32_t width, height; // of the swapchain
} fg_vk;

static const char *fg_vk_error = "";

static void fg_vk_destroy_swapchain(fg_vk *v) {
	if (!v->swapchain) return;
	vkDeviceWaitIdle(v->device);
	for (uint32_t i = 0; i < v->image_count; i++) {
		vkDestroySemaphore(v->device, v->rendered[i], NULL);
		v->rendered[i] = VK_NULL_HANDLE;
	}
	vkDestroySwapchainKHR(v->device, v->swapchain, NULL);
	v->swapchain = VK_NULL_HANDLE;
	v->image_count = 0;
}

static int fg_vk_swapchain(fg_vk *v, uint32_t width, uint32_t height) {
	fg_vk_destroy_swapchain(v);
	VkSurfaceCapabilitiesKHR caps;
	if (vkGetPhysicalDeviceSurfaceCapabilitiesKHR(v->gpu, v->surface, &caps) != VK_SUCCESS) {
		fg_vk_error = "surface capabilities";
		return -1;
	}
	if (!(caps.supportedUsageFlags & VK_IMAGE_USAGE_TRANSFER_DST_BIT)) {
		fg_vk_error = "swapchain images cannot be cleared";
		return -1;
	}
	VkExtent2D extent = caps.currentExtent;
	if (extent.width == UINT32_MAX) {
		extent.width = width < caps.minImageExtent.width ? caps.minImageExtent.width : width;
		extent.height = height < caps.minImageExtent.height ? caps.minImageExtent.height : height;
		if (extent.width > caps.maxImageExtent.width) extent.width = caps.maxImageExtent.width;
		if (extent.height > caps.maxImageExtent.height) extent.height = caps.maxImageExtent.height;
	}
	uint32_t count = caps.minImageCount + 1;
	if (caps.maxImageCount && count > caps.maxImageCount) count = caps.maxImageCount;
	if (count > FG_VK_MAX_IMAGES) count = FG_VK_MAX_IMAGES;
	VkCompositeAlphaFlagBitsKHR alpha = VK_COMPOSITE_ALPHA_OPAQUE_BIT_KHR;
	if (!(caps.supportedCompositeAlpha & alpha)) alpha = VK_COMPOSITE_ALPHA_INHERIT_BIT_KHR;
	VkSwapchainCreateInfoKHR info = {
		.sType = VK_STRUCTURE_TYPE_SWAPCHAIN_CREATE_INFO_KHR,
		.surface = v->surface,
		.minImageCount = count,
		.imageFormat = v->format,
		.imageColorSpace = VK_COLOR_SPACE_SRGB_NONLINEAR_KHR,
		.imageExtent = extent,
		.imageArrayLayers = 1,
		.imageUsage = VK_IMAGE_USAGE_TRANSFER_DST_BIT,
		.imageSharingMode = VK_SHARING_MODE_EXCLUSIVE,
		.preTransform = caps.currentTransform,
		.compositeAlpha = alpha,
		.presentMode = v->mode,
		.clipped = VK_TRUE,
	};
	if (vkCreateSwapchainKHR(v->device, &info, NULL, &v->swapchain) != VK_SUCCESS) {
		fg_vk_error = "creating the swapchain";
		return -1;
	}
	uint32_t n = 0;
	vkGetSwapchainImagesKHR(v->device, v->swapchain, &n, NULL);
	if (n > FG_VK_MAX_IMAGES) n = FG_VK_MAX_IMAGES;
	vkGetSwapchainImagesKHR(v->device, v->swapchain, &n, v->images);
	v->image_count = n;
	VkSemaphoreCreateInfo si = {.sType = VK_STRUCTURE_TYPE_SEMAPHORE_CREATE_INFO};
	for (uint32_t i = 0; i < n; i++) {
		if (vkCreateSemaphore(v->device, &si, NULL, &v->rendered[i]) != VK_SUCCESS) {
			fg_vk_error = "creating a semaphore";
			return -1;
		}
	}
	v->width = width;
	v->height = height;
	return 0;
}

// fg_vk_open makes a Vulkan surface on the window's wl_surface and a device to clear it with. 0
// on success, else -1 with fg_vk_error set.
static int fg_vk_open(fg_vk *v, struct wl_display *display, struct wl_surface *surface) {
	const char *exts[] = {VK_KHR_SURFACE_EXTENSION_NAME, VK_KHR_WAYLAND_SURFACE_EXTENSION_NAME};
	VkApplicationInfo app = {.sType = VK_STRUCTURE_TYPE_APPLICATION_INFO, .pApplicationName = "fake-game", .apiVersion = VK_API_VERSION_1_0};
	VkInstanceCreateInfo ii = {
		.sType = VK_STRUCTURE_TYPE_INSTANCE_CREATE_INFO,
		.pApplicationInfo = &app,
		.enabledExtensionCount = 2,
		.ppEnabledExtensionNames = exts,
	};
	if (vkCreateInstance(&ii, NULL, &v->instance) != VK_SUCCESS) {
		fg_vk_error = "creating the instance (is a Vulkan driver installed?)";
		return -1;
	}
	VkWaylandSurfaceCreateInfoKHR wi = {
		.sType = VK_STRUCTURE_TYPE_WAYLAND_SURFACE_CREATE_INFO_KHR,
		.display = display,
		.surface = surface,
	};
	if (vkCreateWaylandSurfaceKHR(v->instance, &wi, NULL, &v->surface) != VK_SUCCESS) {
		fg_vk_error = "creating the Wayland surface";
		return -1;
	}

	uint32_t ngpu = 0;
	vkEnumeratePhysicalDevices(v->instance, &ngpu, NULL);
	VkPhysicalDevice gpus[16];
	if (ngpu > 16) ngpu = 16;
	vkEnumeratePhysicalDevices(v->instance, &ngpu, gpus);
	for (uint32_t g = 0; g < ngpu && !v->gpu; g++) {
		uint32_t nfam = 0;
		vkGetPhysicalDeviceQueueFamilyProperties(gpus[g], &nfam, NULL);
		VkQueueFamilyProperties fams[16];
		if (nfam > 16) nfam = 16;
		vkGetPhysicalDeviceQueueFamilyProperties(gpus[g], &nfam, fams);
		for (uint32_t f = 0; f < nfam; f++) {
			VkBool32 present = VK_FALSE;
			vkGetPhysicalDeviceSurfaceSupportKHR(gpus[g], f, v->surface, &present);
			if (present && (fams[f].queueFlags & VK_QUEUE_GRAPHICS_BIT)) {
				v->gpu = gpus[g];
				v->family = f;
				break;
			}
		}
	}
	if (!v->gpu) {
		fg_vk_error = "no device presents to the Wayland surface";
		return -1;
	}

	float priority = 1;
	VkDeviceQueueCreateInfo qi = {
		.sType = VK_STRUCTURE_TYPE_DEVICE_QUEUE_CREATE_INFO,
		.queueFamilyIndex = v->family,
		.queueCount = 1,
		.pQueuePriorities = &priority,
	};
	const char *dexts[] = {VK_KHR_SWAPCHAIN_EXTENSION_NAME};
	VkDeviceCreateInfo di = {
		.sType = VK_STRUCTURE_TYPE_DEVICE_CREATE_INFO,
		.queueCreateInfoCount = 1,
		.pQueueCreateInfos = &qi,
		.enabledExtensionCount = 1,
		.ppEnabledExtensionNames = dexts,
	};
	if (vkCreateDevice(v->gpu, &di, NULL, &v->device) != VK_SUCCESS) {
		fg_vk_error = "creating the device";
		return -1;
	}
	vkGetDeviceQueue(v->device, v->family, 0, &v->queue);

	uint32_t nfmt = 0;
	vkGetPhysicalDeviceSurfaceFormatsKHR(v->gpu, v->surface, &nfmt, NULL);
	VkSurfaceFormatKHR fmts[64];
	if (nfmt > 64) nfmt = 64;
	vkGetPhysicalDeviceSurfaceFormatsKHR(v->gpu, v->surface, &nfmt, fmts);
	if (!nfmt) {
		fg_vk_error = "the surface has no formats";
		return -1;
	}
	// A UNORM format keeps the window's color as given (an sRGB one would re-encode it).
	v->format = fmts[0].format;
	for (uint32_t i = 0; i < nfmt; i++) {
		if (fmts[i].format == VK_FORMAT_B8G8R8A8_UNORM || fmts[i].format == VK_FORMAT_R8G8B8A8_UNORM) {
			v->format = fmts[i].format;
			break;
		}
	}
	// FIFO waits for the compositor's frame callbacks, which stop while the window is hidden:
	// prefer a mode that never blocks the loop.
	uint32_t nmode = 0;
	vkGetPhysicalDeviceSurfacePresentModesKHR(v->gpu, v->surface, &nmode, NULL);
	VkPresentModeKHR modes[16];
	if (nmode > 16) nmode = 16;
	vkGetPhysicalDeviceSurfacePresentModesKHR(v->gpu, v->surface, &nmode, modes);
	v->mode = VK_PRESENT_MODE_FIFO_KHR;
	for (uint32_t i = 0; i < nmode; i++) {
		if (modes[i] == VK_PRESENT_MODE_MAILBOX_KHR) v->mode = modes[i];
		if (modes[i] == VK_PRESENT_MODE_IMMEDIATE_KHR && v->mode != VK_PRESENT_MODE_MAILBOX_KHR) v->mode = modes[i];
	}

	VkCommandPoolCreateInfo pi = {
		.sType = VK_STRUCTURE_TYPE_COMMAND_POOL_CREATE_INFO,
		.flags = VK_COMMAND_POOL_CREATE_RESET_COMMAND_BUFFER_BIT,
		.queueFamilyIndex = v->family,
	};
	VkCommandBufferAllocateInfo ai = {
		.sType = VK_STRUCTURE_TYPE_COMMAND_BUFFER_ALLOCATE_INFO,
		.level = VK_COMMAND_BUFFER_LEVEL_PRIMARY,
		.commandBufferCount = 1,
	};
	VkFenceCreateInfo fi = {.sType = VK_STRUCTURE_TYPE_FENCE_CREATE_INFO};
	VkSemaphoreCreateInfo si = {.sType = VK_STRUCTURE_TYPE_SEMAPHORE_CREATE_INFO};
	if (vkCreateCommandPool(v->device, &pi, NULL, &v->pool) != VK_SUCCESS ||
		(ai.commandPool = v->pool, vkAllocateCommandBuffers(v->device, &ai, &v->cmd) != VK_SUCCESS) ||
		vkCreateFence(v->device, &fi, NULL, &v->fence) != VK_SUCCESS ||
		vkCreateSemaphore(v->device, &si, NULL, &v->acquired) != VK_SUCCESS) {
		fg_vk_error = "creating the command buffer";
		return -1;
	}
	return 0;
}

static void fg_vk_barrier(VkCommandBuffer cmd, VkImage image, VkImageLayout from, VkImageLayout to,
			VkAccessFlags src, VkAccessFlags dst, VkPipelineStageFlags src_stage, VkPipelineStageFlags dst_stage) {
	VkImageMemoryBarrier b = {
		.sType = VK_STRUCTURE_TYPE_IMAGE_MEMORY_BARRIER,
		.srcAccessMask = src,
		.dstAccessMask = dst,
		.oldLayout = from,
		.newLayout = to,
		.srcQueueFamilyIndex = VK_QUEUE_FAMILY_IGNORED,
		.dstQueueFamilyIndex = VK_QUEUE_FAMILY_IGNORED,
		.image = image,
		.subresourceRange = {VK_IMAGE_ASPECT_COLOR_BIT, 0, 1, 0, 1},
	};
	vkCmdPipelineBarrier(cmd, src_stage, dst_stage, 0, 0, NULL, 0, NULL, 1, &b);
}

// fg_vk_frame clears a swapchain image of width x height to color (0xRRGGBB) and presents it. 1
// when a frame was presented, 0 when none was free yet, -1 on failure (fg_vk_error set).
static int fg_vk_frame(fg_vk *v, uint32_t width, uint32_t height, uint32_t color) {
	if (!v->swapchain || width != v->width || height != v->height) {
		if (fg_vk_swapchain(v, width, height) < 0) return -1;
	}
	uint32_t index;
	VkResult r = vkAcquireNextImageKHR(v->device, v->swapchain, 100000000, v->acquired, VK_NULL_HANDLE, &index);
	if (r == VK_TIMEOUT || r == VK_NOT_READY) return 0;
	if (r == VK_ERROR_OUT_OF_DATE_KHR) {
		fg_vk_destroy_swapchain(v);
		return 0;
	}
	if (r != VK_SUCCESS && r != VK_SUBOPTIMAL_KHR) {
		fg_vk_error = "acquiring an image";
		return -1;
	}

	VkImage image = v->images[index];
	VkCommandBufferBeginInfo bi = {
		.sType = VK_STRUCTURE_TYPE_COMMAND_BUFFER_BEGIN_INFO,
		.flags = VK_COMMAND_BUFFER_USAGE_ONE_TIME_SUBMIT_BIT,
	};
	vkResetCommandBuffer(v->cmd, 0);
	vkBeginCommandBuffer(v->cmd, &bi);
	fg_vk_barrier(v->cmd, image, VK_IMAGE_LAYOUT_UNDEFINED, VK_IMAGE_LAYOUT_TRANSFER_DST_OPTIMAL, 0,
		VK_ACCESS_TRANSFER_WRITE_BIT, VK_PIPELINE_STAGE_TRANSFER_BIT, VK_PIPELINE_STAGE_TRANSFER_BIT);
	VkClearColorValue c = {.float32 = {((color >> 16) & 0xff) / 255.0f, ((color >> 8) & 0xff) / 255.0f, (color & 0xff) / 255.0f, 1}};
	VkImageSubresourceRange range = {VK_IMAGE_ASPECT_COLOR_BIT, 0, 1, 0, 1};
	vkCmdClearColorImage(v->cmd, image, VK_IMAGE_LAYOUT_TRANSFER_DST_OPTIMAL, &c, 1, &range);
	fg_vk_barrier(v->cmd, image, VK_IMAGE_LAYOUT_TRANSFER_DST_OPTIMAL, VK_IMAGE_LAYOUT_PRESENT_SRC_KHR,
		VK_ACCESS_TRANSFER_WRITE_BIT, 0, VK_PIPELINE_STAGE_TRANSFER_BIT, VK_PIPELINE_STAGE_BOTTOM_OF_PIPE_BIT);
	vkEndCommandBuffer(v->cmd);

	VkPipelineStageFlags wait = VK_PIPELINE_STAGE_TRANSFER_BIT;
	VkSubmitInfo si = {
		.sType = VK_STRUCTURE_TYPE_SUBMIT_INFO,
		.waitSemaphoreCount = 1,
		.pWaitSemaphores = &v->acquired,
		.pWaitDstStageMask = &wait,
		.commandBufferCount = 1,
		.pCommandBuffers = &v->cmd,
		.signalSemaphoreCount = 1,
		.pSignalSemaphores = &v->rendered[index],
	};
	if (vkQueueSubmit(v->queue, 1, &si, v->fence) != VK_SUCCESS) {
		fg_vk_error = "submitting the clear";
		return -1;
	}
	// One frame in flight: the acquire semaphore and the command buffer are free again after it.
	vkWaitForFences(v->device, 1, &v->fence, VK_TRUE, UINT64_MAX);
	vkResetFences(v->device, 1, &v->fence);

	VkPresentInfoKHR pi = {
		.sType = VK_STRUCTURE_TYPE_PRESENT_INFO_KHR,
		.waitSemaphoreCount = 1,
		.pWaitSemaphores = &v->rendered[index],
		.swapchainCount = 1,
		.pSwapchains = &v->swapchain,
		.pImageIndices = &index,
	};
	r = vkQueuePresentKHR(v->queue, &pi);
	if (r == VK_ERROR_OUT_OF_DATE_KHR || r == VK_SUBOPTIMAL_KHR) {
		fg_vk_destroy_swapchain(v);
		return 1;
	}
	if (r != VK_SUCCESS) {
		fg_vk_error = "presenting";
		return -1;
	}
	return 1;
}

#endif
