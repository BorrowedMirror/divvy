//go:build linux && cgo && vulkan

package main

// The vulkan tag builds --vulkan in (vulkan.h): it needs the Vulkan headers and loader.

/*
#cgo pkg-config: vulkan
#cgo CFLAGS: -DFG_VULKAN
*/
import "C"
