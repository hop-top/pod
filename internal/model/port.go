package model

import "sort"

// BasePort is the starting port for model instances.
const BasePort = 8741

// PortAllocator assigns sequential ports from BasePort,
// reusing gaps left by stopped models.
type PortAllocator struct {
	used map[int]string // port -> instance ID
}

// NewPortAllocator creates an empty allocator.
func NewPortAllocator() *PortAllocator {
	return &PortAllocator{used: make(map[int]string)}
}

// LoadFrom initializes the allocator from existing instances.
func (a *PortAllocator) LoadFrom(instances []ModelInstance) {
	for _, inst := range instances {
		if inst.Status != StatusStopped {
			a.used[inst.Port] = inst.ID
		}
	}
}

// Assign returns the next available port and records it.
func (a *PortAllocator) Assign(instanceID string) int {
	port := BasePort
	for {
		if _, taken := a.used[port]; !taken {
			a.used[port] = instanceID
			return port
		}
		port++
	}
}

// Free releases a port assignment.
func (a *PortAllocator) Free(port int) {
	delete(a.used, port)
}

// UsedPorts returns all assigned ports sorted ascending.
func (a *PortAllocator) UsedPorts() []int {
	ports := make([]int, 0, len(a.used))
	for p := range a.used {
		ports = append(ports, p)
	}
	sort.Ints(ports)
	return ports
}
