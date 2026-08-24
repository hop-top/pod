package model

import "testing"

func TestPortAllocator_Sequential(t *testing.T) {
	a := NewPortAllocator()
	p1 := a.Assign("inst-1")
	p2 := a.Assign("inst-2")
	p3 := a.Assign("inst-3")

	if p1 != BasePort {
		t.Errorf("first port = %d, want %d", p1, BasePort)
	}
	if p2 != BasePort+1 {
		t.Errorf("second port = %d, want %d",
			p2, BasePort+1)
	}
	if p3 != BasePort+2 {
		t.Errorf("third port = %d, want %d",
			p3, BasePort+2)
	}
}

func TestPortAllocator_GapReuse(t *testing.T) {
	a := NewPortAllocator()
	a.Assign("inst-1")       // 8741
	p2 := a.Assign("inst-2") // 8742
	a.Assign("inst-3")       // 8743

	a.Free(p2) // free 8742

	p4 := a.Assign("inst-4")
	if p4 != BasePort+1 {
		t.Errorf("reused port = %d, want %d",
			p4, BasePort+1)
	}
}

func TestPortAllocator_LoadFrom(t *testing.T) {
	a := NewPortAllocator()
	a.LoadFrom([]ModelInstance{
		{ID: "a", Port: 8741, Status: StatusReady},
		{ID: "b", Port: 8742, Status: StatusStopped},
		{ID: "c", Port: 8743, Status: StatusStarting},
	})

	p := a.Assign("new")
	// 8741 is used, 8742 is stopped (free), 8743 is used
	if p != 8742 {
		t.Errorf("port = %d, want 8742", p)
	}
}

func TestPortAllocator_UsedPorts(t *testing.T) {
	a := NewPortAllocator()
	a.Assign("a")
	a.Assign("b")
	ports := a.UsedPorts()
	if len(ports) != 2 {
		t.Fatalf("UsedPorts len = %d, want 2", len(ports))
	}
	if ports[0] != BasePort || ports[1] != BasePort+1 {
		t.Errorf("UsedPorts = %v", ports)
	}
}
