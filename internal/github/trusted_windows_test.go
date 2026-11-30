//go:build windows

package github

import (
	"os"
	"path/filepath"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestTrustedACLInheritedServicingAuthority(t *testing.T) {
	// Captured runner shape: Administrators owner; inherited TrustedInstaller
	// full control (2032127, flags 16), SYSTEM/Admin full, Users/AppPackages RX.
	const installer = "S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464"
	const uid = "S-1-5-21-101-202-303-1001"
	const otherService = "S-1-5-80-1-2-3-4-5"
	paths := []string{t.TempDir()}
	file := filepath.Join(paths[0], "tool.exe")
	if err := os.WriteFile(file, []byte("synthetic executable"), 0600); err != nil {
		t.Fatal(err)
	}
	paths = append(paths, file)
	cases := []struct {
		name, sid, flags, rights string
		want                     bool
	}{
		{"inherited-installer-full", installer, "ID", "0x1f01ff", true},
		{"explicit-installer-full", installer, "", "0x1f01ff", true},
		{"system-full", "S-1-5-18", "ID", "0x1f01ff", true},
		{"admin-full", "S-1-5-32-544", "ID", "0x1f01ff", true},
		{"current-user-full", uid, "ID", "0x1f01ff", true},
		{"other-service-full", otherService, "ID", "0x1f01ff", false},
		{"users-full", "S-1-5-32-545", "ID", "0x1f01ff", false},
		{"everyone-full", "S-1-1-0", "ID", "0x1f01ff", false},
		{"users-delete-object", "S-1-5-32-545", "ID", "0x10000", false},
		{"users-write-dacl", "S-1-5-32-545", "ID", "0x40000", false},
		{"inherit-only-service", otherService, "CIIO", "0x1f01ff", true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			sd, err := windows.SecurityDescriptorFromString("O:BAG:BAD:P(A;" + test.flags + ";" + test.rights + ";;;" + test.sid + ")(A;ID;FA;;;SY)(A;ID;FA;;;BA)(A;ID;0x1200a9;;;BU)(A;ID;0x1200a9;;;S-1-15-2-1)")
			if err != nil {
				t.Fatal(err)
			}
			owner, _, err := sd.Owner()
			if err != nil {
				t.Fatal(err)
			}
			if owner.String() != "S-1-5-32-544" {
				t.Fatal("fixture owner")
			}
			acl, _, err := sd.DACL()
			if err != nil || acl == nil {
				t.Fatal("fixture DACL", err)
			}
			if test.name == "inherited-installer-full" {
				var ace *windows.ACCESS_ALLOWED_ACE
				if windows.GetAce(acl, 0, &ace) != nil || ace == nil {
					t.Fatal("fixture ACE")
				}
				if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || ace.Header.AceFlags != 16 || uint32(ace.Mask) != 2032127 || (*windows.SID)(unsafe.Pointer(&ace.SidStart)).String() != installer {
					t.Fatal("captured ACE shape changed")
				}
			}
			for _, path := range paths {
				ok, step := trustedACLAssessment(path, acl, uid, owner.String())
				if ok != test.want {
					t.Fatalf("ACL verdict %v, step %d; want %v", ok, step, test.want)
				}
				if !ok && step != 6 {
					t.Fatalf("wrong refusal step %d", step)
				}
			}
		})
	}
}
