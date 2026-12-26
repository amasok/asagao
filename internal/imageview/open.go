package imageview

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/amasok/asagao/internal/childenv"
	"github.com/amasok/asagao/internal/domain/rich"
)

// Attachments come from other people (anyone who can comment on a task), so opening one
// must not run code. On macOS a file is first marked as downloaded (the quarantine
// attribute a browser sets), so Gatekeeper checks it as it would a browser download.
// Files that would run something when opened (apps, scripts, Terminal settings, links,
// installers) are not opened at all: they are shown in Finder / the file manager, where
// the user can still open them deliberately.

// Hooks replaced in tests.
var (
	goos       = runtime.GOOS
	startCmd   = func(name string, args ...string) error { return command(name, args...).Start() }
	quarantine = markQuarantine
)

func command(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.Env = childenv.Environ()
	return cmd
}

// riskyExts run code, change settings or open other locations when opened. In order:
// programs and Automator / Shortcuts files, scripts, Java, places on other computers (and
// Safari's and Finder's files that lead there), remote desktops and VPNs, pages a browser
// opens from file:// with their scripts, installers, disk images and virtual machines,
// profiles and certificates, plug-ins of the system, extensions of applications that run
// code, Linux programs and packages, Windows programs (for Wine). Office documents with
// macros are not here: Office asks before it runs them.
var riskyExts = map[string]bool{}

func init() {
	for _, e := range strings.Fields(`
		app command terminal term tool workflow wflow action caction service shortcut definition
		sh bash zsh csh tcsh ksh fish py pyw pyc pyz pyzw pl pm rb rbw php php3 php4 phtml js mjs cjs jse jxa scpt scptd applescript osascript lua tcl
		jar class jnlp
		webloc inetloc fileloc afploc ftploc atloc mailloc newsloc smbloc vncloc nslloc url desktop lnk webarchive alfredworkflow
		webbookmark webhistory download ssdownload savedsearch cannedsearch
		rdp rdg vnc ica tblk ovpn remmina vv internetconnect networkconnect
		html htm xhtml xhtm xht shtml jhtml mht mhtml svg svgz xml xsl xslt xbl swf
		pkg mpkg xip air ipa ipsw apk
		dmg dmgpart smi iso img udif cdr dvdr toast asif sparseimage sparsebundle backupbundle vhd vhdx ova ovf vbox vmx utm pvm
		mobileconfig configprofile provisionprofile mobileprovision
		cer cert crt der pem p7b p7c p12 pfx pkcs12 keychain keychain-db
		bundle plugin prefpane sysprefex saver qtz kext dext dylib so dll qlgenerator mdimporter osax seplugin appex xpc wdgt widget
		safariextz crx xpi vsix oxt mcpb dxt alfredpreferences popclipext popclipextz bttpreset kmmacros lbaction vbox-extpack
		appimage run bin out elf deb rpm snap flatpak flatpakref flatpakrepo ymp
		exe msi msp msix appx com pif bat cmd ps1 psm1 vbs vbe wsf wsh hta chm scr cpl reg inf gadget msc
	`) {
		riskyExts["."+e] = true
	}
}

// Risky reports whether opening path could run code: a risky extension (ignoring case
// and trailing dots or spaces), an executable file, which macOS opens in Terminal, or on
// Linux, where the content can choose the application, a content of a risky kind.
func Risky(path string) bool {
	ext := strings.ToLower(strings.TrimRight(filepath.Ext(strings.TrimRight(path, ". ")), ". "))
	if riskyExts[ext] {
		return true
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&0o111 != 0 {
		return true
	}
	return goos == "linux" && riskyContent(path)
}

// OpenExternal opens files in the OS default viewer (macOS: open, Linux: xdg-open).
// Risky files are shown in the file manager instead (see OpenFiles).
func OpenExternal(paths ...string) error {
	_, err := OpenFiles(paths...)
	return err
}

// OpenFiles opens files in the OS default app after marking them as downloaded. Risky
// files are not opened but shown in Finder (macOS) or their folder is opened (Linux);
// revealed lists them so the caller can say so.
func OpenFiles(paths ...string) (revealed []string, err error) {
	return openUnless(Risky, paths)
}

// OpenImages opens the images of a task in the OS viewer. A text may name any attachment as
// its image, so only files with an image's name are opened without the user having chosen
// them: the others are shown in the file manager, as risky files are.
func OpenImages(paths ...string) error {
	_, err := openUnless(func(p string) bool { return !imageName(p) || Risky(p) }, paths)
	return err
}

// imageName reports whether path is named as an image: those asagao shows, and those only
// the OS viewer does.
func imageName(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".tif", ".tiff", ".heif", ".avif", ".jfif", ".jxl", ".jp2":
		return true
	}
	return rich.IsImageName(path)
}

func openUnless(reveal func(path string) bool, paths []string) (revealed []string, err error) {
	var open []string
	for _, p := range paths {
		if err := quarantine(p); err != nil {
			return nil, err
		}
		if reveal(p) {
			revealed = append(revealed, p)
		} else {
			open = append(open, p)
		}
	}
	switch goos {
	case "darwin":
		if len(open) > 0 {
			if err := startCmd("open", open...); err != nil {
				return nil, err
			}
		}
		if len(revealed) > 0 {
			if err := startCmd("open", append([]string{"-R"}, revealed...)...); err != nil {
				return nil, err
			}
		}
		return revealed, nil
	case "linux":
		for _, p := range open {
			if err := startCmd("xdg-open", p); err != nil {
				return nil, err
			}
		}
		dirs := map[string]bool{}
		for _, p := range revealed {
			if d := filepath.Dir(p); !dirs[d] {
				dirs[d] = true
				if err := startCmd("xdg-open", d); err != nil {
					return nil, err
				}
			}
		}
		return revealed, nil
	}
	return nil, errors.New("unsupported OS: " + goos)
}
