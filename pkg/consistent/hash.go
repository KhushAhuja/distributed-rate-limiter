package consistent

import (
	"hash/crc32"
	"sort"
	"strconv"
	"sync"
)

type HashRing struct {
	mu       sync.RWMutex
	nodes    map[uint32]string
	sorted   []uint32
	replicas int
}

func NewHashRing(replicas int, nodes []string) *HashRing {
	ring := &HashRing{
		nodes:    make(map[uint32]string),
		replicas: replicas,
	}
	for _, node := range nodes {
		ring.addNode(node)
	}
	sort.Slice(ring.sorted, func(i, j int) bool {
		return ring.sorted[i] < ring.sorted[j]
	})
	return ring
}

func (r *HashRing) addNode(node string) {
	for i := 0; i < r.replicas; i++ {
		virtualKey := node + ":" + strconv.Itoa(i)
		hash := hashKey(virtualKey)
		r.nodes[hash] = node
		r.sorted = append(r.sorted, hash)
	}
}

func (r *HashRing) GetNode(key string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if len(r.sorted) == 0 {
		return ""
	}

	hash := hashKey(key)
	idx := sort.Search(len(r.sorted), func(i int) bool {
		return r.sorted[i] >= hash
	})

	if idx >= len(r.sorted) {
		idx = 0
	}

	return r.nodes[r.sorted[idx]]
}

func (r *HashRing) AddNode(node string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.addNode(node)
	sort.Slice(r.sorted, func(i, j int) bool {
		return r.sorted[i] < r.sorted[j]
	})
}

func (r *HashRing) RemoveNode(node string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	updatedSorted := make([]uint32, 0, len(r.sorted))
	for i := 0; i < r.replicas; i++ {
		virtualKey := node + ":" + strconv.Itoa(i)
		hash := hashKey(virtualKey)
		delete(r.nodes, hash)
	}
	for _, h := range r.sorted {
		if _, exists := r.nodes[h]; exists {
			updatedSorted = append(updatedSorted, h)
		}
	}
	r.sorted = updatedSorted
}

func (r *HashRing) NodeCount() int {
	r.mu.RLock()
	defer r.mu.RUnlock()

	unique := make(map[string]struct{})
	for _, node := range r.nodes {
		unique[node] = struct{}{}
	}
	return len(unique)
}

func hashKey(key string) uint32 {
	return crc32.ChecksumIEEE([]byte(key))
}
