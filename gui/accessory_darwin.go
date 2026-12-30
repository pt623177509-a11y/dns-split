//go:build darwin

package main

import (
	"log"

	"github.com/ebitengine/purego"
)

// hideDockIcon 把 App 的激活策略从 Viva 启动时设的 Regular 改为 Accessory：
// 只在菜单栏显示状态图标，不在程序坞（Dock）和 Cmd+Tab 里出现。
func hideDockIcon() {
	// AppKit 已由 Viva 加载；再 dlopen 一次确保 NSApplication 类可用。
	if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_LAZY|purego.RTLD_GLOBAL); err != nil {
		log.Printf("hideDockIcon dlopen AppKit: %v", err)
		return
	}
	objc, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		log.Printf("hideDockIcon dlopen libobjc: %v", err)
		return
	}
	var objcGetClass func(string) uintptr
	var selRegisterName func(string) uintptr
	var msgSend0 func(obj, sel uintptr) uintptr
	var msgSend1 func(obj, sel, arg uintptr) uintptr
	purego.RegisterLibFunc(&objcGetClass, objc, "objc_getClass")
	purego.RegisterLibFunc(&selRegisterName, objc, "sel_registerName")
	purego.RegisterLibFunc(&msgSend0, objc, "objc_msgSend")
	purego.RegisterLibFunc(&msgSend1, objc, "objc_msgSend")

	cls := objcGetClass("NSApplication")
	if cls == 0 {
		return
	}
	app := msgSend0(cls, selRegisterName("sharedApplication"))
	if app == 0 {
		return
	}
	// NSApplicationActivationPolicyAccessory = 1
	msgSend1(app, selRegisterName("setActivationPolicy:"), 1)
}
