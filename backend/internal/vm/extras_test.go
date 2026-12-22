package vm

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
)

func TestLendRecordsNodesBeforeALaterFailure(t *testing.T) {
	m, _ := newTestManager(t)
	m.byID = t.TempDir()
	m.sysDir, m.devDir = t.TempDir(), t.TempDir()
	disk := filepath.Join(t.TempDir(), "sda")
	if err := os.WriteFile(disk, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(m.byID, "ata-disk")
	if err := os.Symlink(disk, link); err != nil {
		t.Fatal(err)
	}
	// A plugged-in USB device whose node is missing: its chown fails.
	usb := filepath.Join(m.sysDir, "bus/usb/devices/1-1")
	os.MkdirAll(usb, 0o755)
	for file, value := range map[string]string{"idVendor": "046d", "idProduct": "c52b", "busnum": "1", "devnum": "2"} {
		os.WriteFile(filepath.Join(usb, file), []byte(value+"\n"), 0o644)
	}
	vm := VM{Name: "box", Disks: []Disk{{Path: link}}, USB: []string{"046d:c52b"}}
	if err := m.lend(vm); err == nil {
		t.Fatal("missing USB node lent")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !slices.Contains(m.borrowed["box"], disk) {
		t.Fatalf("changed disk not recorded: %v", m.borrowed)
	}
	m.release()
	if _, ok := m.borrowed["box"]; ok {
		t.Fatal("nodes of a failed start never returned")
	}
}

// QEMU holds a lock on the image a running VM uses directly. Its settings
// can still be changed and the image is still listed; a copy of it is
// refused, as it would be of a disk in the middle of a write.
func TestImageOfARunningVM(t *testing.T) {
	m, runner := newTestManager(t)
	ctx := context.Background()
	mounted := []string{"data", "fast"}
	image := filepath.Join(m.mountRoot, "data", "media", "fertig.qcow2")
	if err := os.WriteFile(image, []byte("image"), 0o660); err != nil {
		t.Fatal(err)
	}
	if err := m.Create(ctx, VM{Name: "box", Template: "linux", MemoryMiB: 1024, VCPUs: 1, Disks: []Disk{{Path: image}}}, mounted); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(m.pidDir, "box.pid"), []byte(strconv.Itoa(os.Getpid())), 0o644); err != nil {
		t.Fatal(err)
	}
	runner.locked = image

	if err := m.Update(ctx, "box", Change{Autostart: true, MemoryMiB: 1024, VCPUs: 1}, mounted); err != nil {
		t.Errorf("autostart of a running VM: %v", err)
	}
	if vm := m.List(mounted)[0]; vm.State != "running" || !vm.Autostart || vm.Disks[0].Path != image {
		t.Errorf("after the change: %+v", vm)
	}
	if images := m.Images(ctx, mounted); len(images) != 1 || images[0].UsedBy != "box" || images[0].VirtualBytes != 3*gib {
		t.Errorf("images = %+v", images)
	}
	copied := VM{Name: "kopie", Template: "linux", MemoryMiB: 1024, VCPUs: 1, Disks: []Disk{{Format: "qcow2", Volume: "fast", Source: image}}}
	if err := m.Create(ctx, copied, mounted); !errors.Is(err, ErrBadImage) {
		t.Errorf("copy of an image in use: %v", err)
	}
}
