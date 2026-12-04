package app

import (
	"fmt"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// osVersion is Windows' edition, feature update and build, as 设置 → 系统 →
// 关于 shows them: "Windows 11 24H2 (10.0.26100)".
func osVersion() string {
	v := windows.RtlGetVersion()
	name := "Windows 10"
	if v.BuildNumber >= 22000 { // 11 still answers 10.0
		name = "Windows 11"
	}
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, registry.QUERY_VALUE); err == nil {
		if dv, _, err := k.GetStringValue("DisplayVersion"); err == nil && dv != "" {
			name += " " + dv
		}
		k.Close()
	}
	return fmt.Sprintf("%s (%d.%d.%d)", name, v.MajorVersion, v.MinorVersion, v.BuildNumber)
}

// displayClass is the device class of display adapters; each adapter is a
// numbered subkey holding its driver's description and version.
const displayClass = `SYSTEM\CurrentControlSet\Control\Class\{4d36e968-e325-11ce-bfc1-08002be10318}`

// gpuNames lists every display adapter with its driver version: a machine
// with two GPUs plays on either (#27), and a decode failure depends on the
// driver (#52).
func gpuNames() []string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, displayClass, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil
	}
	defer k.Close()
	subs, err := k.ReadSubKeyNames(-1)
	if err != nil {
		return nil
	}
	var names []string
	for _, s := range subs {
		if len(s) != 4 || strings.Trim(s, "0123456789") != "" { // 0000, 0001…; not Properties
			continue
		}
		a, err := registry.OpenKey(k, s, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		desc, _, err := a.GetStringValue("DriverDesc")
		ver, _, _ := a.GetStringValue("DriverVersion")
		a.Close()
		if err != nil || desc == "" || strings.Contains(desc, "Basic Display") || strings.Contains(desc, "Remote Display") {
			continue
		}
		if ver != "" {
			desc += " 驱动 " + ver
		}
		names = append(names, desc)
	}
	return names
}
