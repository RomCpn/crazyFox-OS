package installer

import (
	"strings"
	"testing"
)

const sample = `{"blockdevices":[
 {"name":"sda","path":"/dev/sda","type":"disk","size":500107862016,"model":"Samsung SSD 860 ","tran":"sata","rm":false,"ro":false,"children":[
   {"name":"sda1","path":"/dev/sda1","type":"part","size":536870912,"fstype":"vfat","label":"SYSTEM","partlabel":"EFI system partition"},
   {"name":"sda2","path":"/dev/sda2","type":"part","size":499000000000,"fstype":"ntfs","label":"Windows"}]},
 {"name":"sdb","path":"/dev/sdb","type":"disk","size":16008609792,"model":"SanDisk","tran":"usb","rm":true,"ro":false,"children":[
   {"name":"sdb1","path":"/dev/sdb1","type":"part","size":1600000000,"fstype":"iso9660","label":"CRAZYFOX","mountpoint":"/run/live/medium"}]},
 {"name":"nvme0n1","path":"/dev/nvme0n1","type":"disk","size":256060514304,"model":"WD Blue","tran":"nvme","rm":false,"ro":false},
 {"name":"sdc","path":"/dev/sdc","type":"disk","size":8000000000,"model":"Petite clé","tran":"usb","rm":true,"ro":false},
 {"name":"sr0","path":"/dev/sr0","type":"rom","size":1600000000,"ro":true},
 {"name":"zram0","path":"/dev/zram0","type":"disk","size":2000000000}
]}`

func TestParseLsblk(t *testing.T) {
	disks, err := ParseLsblk([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	if len(disks) != 4 {
		t.Fatalf("%d disques : %+v", len(disks), disks)
	}
	got := map[string]Disk{}
	for _, d := range disks {
		got[d.Path] = d
	}
	if d := got["/dev/sda"]; !d.Usable() || d.Model != "Samsung SSD 860" || len(d.Systems) != 2 || !strings.Contains(strings.Join(d.Systems, ","), "Windows ntfs") {
		t.Fatalf("sda : %+v", d)
	}
	if d := got["/dev/sdb"]; d.Usable() || !d.LiveMedium {
		t.Fatalf("clé du live proposée : %+v", d)
	}
	if d := got["/dev/sdc"]; d.Usable() || !d.TooSmall {
		t.Fatalf("disque trop petit proposé : %+v", d)
	}
	if !got["/dev/nvme0n1"].Usable() {
		t.Fatal("NVMe refusé")
	}
}

func TestPartitionAndLayout(t *testing.T) {
	cases := map[string]string{"/dev/sda": "/dev/sda2", "/dev/nvme0n1": "/dev/nvme0n1p2", "/dev/mmcblk0": "/dev/mmcblk0p2", "/dev/vda": "/dev/vda2"}
	for d, want := range cases {
		if got := Partition(d, 2); got != want {
			t.Errorf("Partition(%s) = %s", d, got)
		}
	}
	if !strings.Contains(Layout(true), typeESP) || strings.Contains(Layout(true), typeBIOSBoot) || !strings.Contains(Layout(false), typeBIOSBoot) {
		t.Fatal("plan de partitionnement")
	}
	for _, bad := range []string{"/dev/sda1", "/dev/../etc", "/dev/zram0", "/dev/loop0", "sda", "/dev/nvme0n1p1"} {
		if ValidPath(bad) {
			t.Errorf("%s accepté", bad)
		}
	}
}
