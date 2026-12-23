package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/gen2brain/iup-go/iup"
)

const (
	optionsFile       = "ig2_options.cfg"
	optionsFileSize   = 92
	dxWrapperAPI      = "https://api.github.com/repos/elishacloud/dxwrapper/releases/latest"
	maxReleaseZipSize = 32 << 20
	maxAssetSize      = 24 << 20
)

var resolutionPattern = regexp.MustCompile(`(?i)^\s*(\d+)\s*x\s*(\d+)\s*x\s*(\d+)\s*$`)

type releaseInfo struct {
	TagName string `json:"tag_name"`
	Assets  []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
		Digest             string `json:"digest"`
	} `json:"assets"`
}

func init() { iup.EntryPoint(main) }

func main() {
	if runtime.GOOS != "windows" {
		fmt.Fprintln(os.Stderr, "This application is for Windows only.")
		return
	}

	iup.Open()
	defer iup.Close()

	gameDir := iup.Text().SetAttribute("EXPAND", "HORIZONTAL")
	gameDir.SetAttribute("VALUE", executableDir())
	width := iup.Text().SetAttributes(`VALUE="2560", RASTERSIZE="90x"`)
	height := iup.Text().SetAttributes(`VALUE="1440", RASTERSIZE="90x"`)
	refresh := iup.Text().SetAttributes(`VALUE="240", RASTERSIZE="90x"`)
	readonly := iup.Toggle("Make config readonly").SetAttribute("VALUE", "OFF")
	status := iup.Label("Choose the IG2 game folder, then patch the settings or install DxWrapper.").SetAttribute("EXPAND", "HORIZONTAL")

	browse := iup.Button("Browse...")
	browse.On(iup.ActionCB, func(ih iup.Ihandle) int {
		dlg := iup.FileDlg()
		dlg.SetAttributes(`DIALOGTYPE="DIR", TITLE="Select Industry Giant 2 folder"`)
		dlg.SetAttribute("DIRECTORY", gameDir.GetAttribute("VALUE"))
		iup.Popup(dlg, iup.CENTER, iup.CENTER)
		if dlg.GetInt("STATUS") >= 0 {
			gameDir.SetAttribute("VALUE", dlg.GetAttribute("VALUE"))
		}
		dlg.Destroy()
		return iup.DEFAULT
	})

	patch := iup.Button("Patch resolution settings")
	patch.On(iup.ActionCB, func(ih iup.Ihandle) int {
		w, h, hz, err := parseResolution(width.GetAttribute("VALUE"), height.GetAttribute("VALUE"), refresh.GetAttribute("VALUE"))
		if err == nil {
			err = patchOptions(gameDir.GetAttribute("VALUE"), w, h, hz, readonly.GetAttribute("VALUE") == "ON")
		}
		if err != nil {
			status.SetAttribute("TITLE", "Patch failed: "+err.Error())
			iup.MessageError(0, err.Error())
			return iup.DEFAULT
		}
		msg := fmt.Sprintf("Saved %dx%dx32x%d to %s (backup created).", w, h, hz, filepath.Join(gameDir.GetAttribute("VALUE"), optionsFile))
		status.SetAttribute("TITLE", msg)
		iup.Message("Resolution settings updated", msg)
		return iup.DEFAULT
	})

	install := iup.Button("Download and install DxWrapper")
	install.On(iup.ActionCB, func(ih iup.Ihandle) int {
		status.SetAttribute("TITLE", "Downloading the latest official DxWrapper release...")
		iup.Flush()
		version, err := installDxWrapper(gameDir.GetAttribute("VALUE"))
		if err != nil {
			status.SetAttribute("TITLE", "DxWrapper installation failed: "+err.Error())
			iup.MessageError(0, err.Error())
			return iup.DEFAULT
		}
		msg := fmt.Sprintf("Installed DxWrapper %s with the Direct3D resolution hack enabled. Existing files were backed up.", version)
		status.SetAttribute("TITLE", msg)
		iup.Message("DxWrapper installed", msg)
		return iup.DEFAULT
	})

	rows := []iup.Ihandle{
		iup.Label("Industry Giant 2 folder:"),
		iup.Hbox(gameDir, browse).SetAttributes(`GAP="6"`),
		iup.Label("Resolution (width × height):"),
		iup.Hbox(iup.Label("Width"), width, iup.Label("Height"), height).SetAttributes(`GAP="8"`),
		iup.Hbox(iup.Label("Refresh rate (Hz):"), refresh).SetAttributes(`GAP="8"`),
		readonly,
		iup.Hbox(patch, install).SetAttributes(`GAP="8"`),
		status,
	}
	content := iup.Vbox(rows...).SetAttributes(`MARGIN="12x12", GAP="8"`)
	dlg := iup.Dialog(content).SetAttributes(`TITLE="IG2 Resolution Tool", RESIZE="NO"`)
	iup.Show(dlg)
	iup.MainLoop()
}

func executableDir() string {
	path, err := os.Executable()
	if err != nil {
		return "."
	}
	return filepath.Dir(path)
}

func parseResolution(widthText, heightText, refreshText string) (uint32, uint32, uint32, error) {
	width, err := parsePositive(widthText, "width")
	if err != nil {
		return 0, 0, 0, err
	}
	height, err := parsePositive(heightText, "height")
	if err != nil {
		return 0, 0, 0, err
	}
	refresh, err := parsePositive(refreshText, "refresh rate")
	if err != nil {
		return 0, 0, 0, err
	}
	if refresh > 1000 {
		return 0, 0, 0, errors.New("refresh rate must be 1000 Hz or less")
	}
	return width, height, refresh, nil
}

func parsePositive(text, field string) (uint32, error) {
	text = strings.TrimSpace(text)
	value, err := strconv.ParseUint(text, 10, 32)
	if err != nil || value == 0 {
		return 0, fmt.Errorf("%s must be a positive whole number", field)
	}
	return uint32(value), nil
}

func patchOptions(folder string, width, height, refresh uint32, readOnly bool) error {
	folder = strings.TrimSpace(folder)
	if folder == "" {
		return errors.New("select the game folder")
	}
	path := filepath.Join(folder, optionsFile)
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if len(data) != optionsFileSize {
		return fmt.Errorf("%s should be %d bytes, but is %d bytes", optionsFile, optionsFileSize, len(data))
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("inspect %s: %w", path, err)
	}
	updated := append([]byte(nil), data...)
	putUint32(updated[4:8], height)
	putUint32(updated[8:12], width)
	putUint32(updated[12:16], 32)
	putUint32(updated[16:20], refresh)
	wasReadOnly := info.Mode().Perm()&0o200 == 0
	if wasReadOnly {
		if err := setConfigReadOnly(path, false); err != nil {
			return err
		}
	}
	if err := backupAndReplace(path, updated); err != nil {
		if wasReadOnly {
			_ = setConfigReadOnly(path, true)
		}
		return err
	}
	if err := setConfigReadOnly(path, readOnly); err != nil {
		return err
	}
	return nil
}

func putUint32(dst []byte, value uint32) {
	dst[0] = byte(value)
	dst[1] = byte(value >> 8)
	dst[2] = byte(value >> 16)
	dst[3] = byte(value >> 24)
}

func setConfigReadOnly(path string, readOnly bool) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	mode := info.Mode()
	if readOnly {
		mode &^= 0o222
	} else {
		mode |= 0o200
	}
	if err := os.Chmod(path, mode); err != nil {
		return fmt.Errorf("set read-only state for %s: %w", filepath.Base(path), err)
	}
	return nil
}

func installDxWrapper(folder string) (string, error) {
	folder = strings.TrimSpace(folder)
	if folder == "" {
		return "", errors.New("select the game folder")
	}
	info, err := os.Stat(folder)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("game folder does not exist: %s", folder)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	client := &http.Client{Timeout: 90 * time.Second}

	release, err := fetchLatestRelease(ctx, client)
	if err != nil {
		return "", err
	}
	assetURL, digest := "", ""
	for _, asset := range release.Assets {
		if asset.Name == "dxwrapper.zip" {
			assetURL, digest = asset.BrowserDownloadURL, asset.Digest
			break
		}
	}
	if assetURL == "" {
		return "", errors.New("latest DxWrapper release did not include dxwrapper.zip")
	}
	archive, err := fetchArchive(ctx, client, assetURL, digest)
	if err != nil {
		return "", err
	}
	files, err := dxWrapperFiles(archive)
	if err != nil {
		return "", err
	}
	ini, err := configureDxWrapperINI(files["dxwrapper.ini"])
	if err != nil {
		return "", err
	}
	files["dxwrapper.ini"] = ini

	targets := map[string]string{
		"ddraw.dll":     "ddraw.dll",
		"dxwrapper.dll": "dxwrapper.dll",
		"dxwrapper.ini": "dxwrapper.ini",
	}
	// Prepare every file before changing any destination.
	staged := make(map[string]string, len(targets))
	for extracted, targetName := range targets {
		tmp, err := stageFile(folder, files[extracted])
		if err != nil {
			cleanupStaged(staged)
			return "", err
		}
		staged[targetName] = tmp
	}
	defer cleanupStaged(staged)

	for _, targetName := range []string{"ddraw.dll", "dxwrapper.dll", "dxwrapper.ini"} {
		destination := filepath.Join(folder, targetName)
		if err := os.Remove(destination); err != nil && !os.IsNotExist(err) {
			return "", fmt.Errorf("replace existing %s: %w", targetName, err)
		}
		if err := os.Rename(staged[targetName], destination); err != nil {
			return "", fmt.Errorf("install %s: %w", targetName, err)
		}
		delete(staged, targetName)
	}
	return release.TagName, nil
}

func fetchLatestRelease(ctx context.Context, client *http.Client) (releaseInfo, error) {
	var release releaseInfo
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, dxWrapperAPI, nil)
	if err != nil {
		return release, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "IG2-Resolution-Tool")
	resp, err := client.Do(req)
	if err != nil {
		return release, fmt.Errorf("fetch DxWrapper release info: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return release, fmt.Errorf("GitHub release lookup returned %s", resp.Status)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&release); err != nil {
		return release, fmt.Errorf("decode DxWrapper release info: %w", err)
	}
	if release.TagName == "" {
		return release, errors.New("GitHub returned an empty DxWrapper release tag")
	}
	return release, nil
}

func fetchArchive(ctx context.Context, client *http.Client, url, expectedDigest string) ([]byte, error) {
	if !strings.HasPrefix(url, "https://github.com/") {
		return nil, errors.New("refusing DxWrapper download from a non-GitHub URL")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "IG2-Resolution-Tool")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download DxWrapper: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("DxWrapper download returned %s", resp.Status)
	}
	if resp.ContentLength > maxReleaseZipSize {
		return nil, errors.New("DxWrapper archive exceeds the size limit")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxReleaseZipSize+1))
	if err != nil {
		return nil, fmt.Errorf("read DxWrapper archive: %w", err)
	}
	if len(data) > maxReleaseZipSize {
		return nil, errors.New("DxWrapper archive exceeds the size limit")
	}
	if strings.HasPrefix(expectedDigest, "sha256:") {
		expected, err := hex.DecodeString(strings.TrimPrefix(expectedDigest, "sha256:"))
		if err != nil || len(expected) != sha256.Size {
			return nil, errors.New("GitHub provided an invalid SHA-256 digest")
		}
		actual := sha256.Sum256(data)
		if !bytes.Equal(actual[:], expected) {
			return nil, errors.New("DxWrapper archive SHA-256 does not match GitHub's release digest")
		}
	} else {
		return nil, errors.New("GitHub release did not provide a SHA-256 digest; refusing unverified download")
	}
	return data, nil
}

func dxWrapperFiles(data []byte) (map[string][]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("open DxWrapper ZIP: %w", err)
	}
	wanted := map[string]string{
		"dxwrapper.dll": "dxwrapper.dll",
		"dxwrapper.ini": "dxwrapper.ini",
		"ddraw.dll":     "ddraw.dll",
	}
	files := make(map[string][]byte, len(wanted))
	for _, zf := range zr.File {
		clean := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(strings.ReplaceAll(zf.Name, "\\", "/"))), "./")
		base := filepath.Base(clean)
		target, ok := wanted[base]
		if !ok || (base == "ddraw.dll" && !strings.Contains("/"+strings.ToLower(clean), "/stub/")) {
			continue
		}
		if _, exists := files[target]; exists {
			return nil, fmt.Errorf("DxWrapper archive has multiple candidates for %s", target)
		}
		if zf.UncompressedSize64 > maxAssetSize {
			return nil, fmt.Errorf("DxWrapper archive member %s is too large", zf.Name)
		}
		r, err := zf.Open()
		if err != nil {
			return nil, fmt.Errorf("open %s in DxWrapper archive: %w", zf.Name, err)
		}
		content, readErr := io.ReadAll(io.LimitReader(r, maxAssetSize+1))
		closeErr := r.Close()
		if readErr != nil {
			return nil, fmt.Errorf("read %s from DxWrapper archive: %w", zf.Name, readErr)
		}
		if closeErr != nil {
			return nil, fmt.Errorf("close %s in DxWrapper archive: %w", zf.Name, closeErr)
		}
		if len(content) > maxAssetSize {
			return nil, fmt.Errorf("DxWrapper archive member %s is too large", zf.Name)
		}
		files[target] = content
	}
	for _, name := range []string{"ddraw.dll", "dxwrapper.dll"} {
		if !isPE32X86(files[name]) {
			return nil, fmt.Errorf("%s is missing or is not a 32-bit x86 Windows DLL", name)
		}
	}
	if len(files["dxwrapper.ini"]) == 0 {
		return nil, errors.New("dxwrapper.ini was not found in the official archive")
	}
	return files, nil
}

func isPE32X86(data []byte) bool {
	if len(data) < 0x40 || data[0] != 'M' || data[1] != 'Z' {
		return false
	}
	peOffset := int(uint32(data[0x3c]) | uint32(data[0x3d])<<8 | uint32(data[0x3e])<<16 | uint32(data[0x3f])<<24)
	if peOffset < 0 || peOffset+26 > len(data) || string(data[peOffset:peOffset+4]) != "PE\x00\x00" {
		return false
	}
	machine := uint16(data[peOffset+4]) | uint16(data[peOffset+5])<<8
	magic := uint16(data[peOffset+24]) | uint16(data[peOffset+25])<<8
	return machine == 0x014c && magic == 0x010b
}

func configureDxWrapperINI(data []byte) ([]byte, error) {
	if !bytes.Contains(data, []byte("[Compatibility]")) || !bytes.Contains(data, []byte("[ddraw]")) {
		return nil, errors.New("DxWrapper INI is missing required sections")
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	text = setINIValue(text, "Compatibility", "EnableDdrawWrapper", "1")
	text = setINIValue(text, "ddraw", "DdrawResolutionHack", "1")
	if strings.Contains(string(data), "\r\n") {
		text = strings.ReplaceAll(text, "\n", "\r\n")
	}
	return []byte(text), nil
}

func setINIValue(text, section, key, value string) string {
	lines := strings.Split(text, "\n")
	sectionName := ""
	foundSection, foundKey := false, false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			sectionName = strings.TrimSpace(trimmed[1 : len(trimmed)-1])
			if strings.EqualFold(sectionName, section) {
				foundSection = true
			}
			continue
		}
		if strings.EqualFold(sectionName, section) {
			parts := strings.SplitN(trimmed, "=", 2)
			if len(parts) == 2 && strings.EqualFold(strings.TrimSpace(parts[0]), key) {
				lines[i] = key + " = " + value
				foundKey = true
			}
		}
	}
	if !foundSection {
		lines = append(lines, "", "["+section+"]", key+" = "+value)
	} else if !foundKey {
		sectionName = ""
		insertAt := len(lines)
		for i, line := range lines {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
				if strings.EqualFold(strings.TrimSpace(trimmed[1:len(trimmed)-1]), section) {
					sectionName = section
					continue
				}
				if strings.EqualFold(sectionName, section) {
					insertAt = i
					break
				}
			} else if sectionName == "" && strings.EqualFold(strings.TrimSpace(trimmed), "["+section+"]") {
				sectionName = section
			}
		}
		lines = append(lines, "")
		lines = append(lines[:insertAt], append([]string{key + " = " + value}, lines[insertAt:]...)...)
	}
	return strings.Join(lines, "\n")
}

func uniqueBackupPath(path string) (string, error) {
	stamp := time.Now().Format("20060102-150405")
	base := path + ".bak-" + stamp
	for n := 0; n < 1000; n++ {
		candidate := base
		if n > 0 {
			candidate = fmt.Sprintf("%s-%d", base, n)
		}
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate, nil
		} else if err != nil {
			return "", err
		}
	}
	return "", errors.New("could not allocate a unique backup filename")
}

func backupAndReplace(path string, data []byte) error {
	backup, err := uniqueBackupPath(path)
	if err != nil {
		return err
	}
	if err := copyExclusive(path, backup); err != nil {
		return fmt.Errorf("back up %s: %w", filepath.Base(path), err)
	}
	tmp, err := stageFile(filepath.Dir(path), data)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("prepare to replace %s: %w", filepath.Base(path), err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = copyExclusive(backup, path)
		return fmt.Errorf("replace %s: %w", filepath.Base(path), err)
	}
	return nil
}

func copyExclusive(source, destination string) error {
	src, err := os.Open(source)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(dst, src)
	closeErr := dst.Close()
	if copyErr != nil {
		os.Remove(destination)
		return copyErr
	}
	if closeErr != nil {
		os.Remove(destination)
		return closeErr
	}
	return nil
}

func stageFile(directory string, data []byte) (string, error) {
	f, err := os.CreateTemp(directory, ".ig2-resolution-*")
	if err != nil {
		return "", fmt.Errorf("create temporary file: %w", err)
	}
	name := f.Name()
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(name)
		return "", fmt.Errorf("write temporary file: %w", err)
	}
	if err := f.Close(); err != nil {
		os.Remove(name)
		return "", fmt.Errorf("close temporary file: %w", err)
	}
	return name, nil
}

func cleanupStaged(files map[string]string) {
	for _, path := range files {
		_ = os.Remove(path)
	}
}
