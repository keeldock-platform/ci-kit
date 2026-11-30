//go:build windows

package github

import (
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"unsafe"
)

const trustedInstallerSID = "S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464"

func trustedPath(path string) bool { ok, _ := trustedPathAssessment(path); return ok }
func trustedPathAssessment(path string) (bool, int) {
	phase := 1
	st, e := os.Stat(path)
	if e != nil || !st.Mode().IsRegular() {
		return false, phase
	}
	phase = 2
	token, e := windows.OpenCurrentProcessToken()
	if e != nil {
		return false, phase
	}
	defer token.Close()
	phase = 3
	user, e := token.GetTokenUser()
	if e != nil {
		return false, phase
	}
	uid := user.User.Sid.String()
	depth := 0
	for p := path; ; p = filepath.Dir(p) {
		depth++
		phase = 100 + depth*10 + 1
		sd, e := windows.GetNamedSecurityInfo(p, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
		if e != nil {
			return false, phase
		}
		phase = 100 + depth*10 + 2
		owner, _, e := sd.Owner()
		if e != nil || owner == nil {
			return false, phase
		}
		phase = 100 + depth*10 + 3
		ownerID := owner.String()
		if ownerID != uid && ownerID != "S-1-5-18" && ownerID != "S-1-5-32-544" && ownerID != trustedInstallerSID {
			return false, phase
		}
		phase = 100 + depth*10 + 4
		acl, _, e := sd.DACL()
		if e != nil || acl == nil {
			return false, phase
		}
		if ok, step := trustedACLAssessment(p, acl, uid, ownerID); !ok {
			return false, 100 + depth*10 + step
		}
		if filepath.Dir(p) == p {
			return true, 0
		}
	}
}

// Keep the Windows servicing authority consistent with the accepted owner set.
// Inspect the actual ACEs without changing permissions on the executable or ancestors.
func trustedACLAssessment(path string, acl *windows.ACL, uid, ownerID string) (bool, int) {
	for i := uint32(0); i < uint32(acl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if windows.GetAce(acl, i, &ace) != nil || ace == nil {
			return false, 5
		}
		if ace.Header.AceFlags&windows.INHERIT_ONLY_ACE != 0 {
			continue
		}
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
			continue
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart)).String()
		info, statErr := os.Stat(path)
		if statErr != nil {
			return false, 5
		}
		write := pathMutationRights(info.IsDir())
		if uint32(ace.Mask)&write != 0 && sid != uid && sid != "S-1-5-18" && sid != "S-1-5-32-544" && sid != trustedInstallerSID && sid != ownerID {
			return false, 6
		}
	}
	return true, 0
}
