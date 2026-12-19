package api

type indexedHeapItem[T any] interface {
	heapBefore(other T) bool
	setHeapIndex(idx int)
}

type indexedMinHeap[T indexedHeapItem[T]] []T

func (h *indexedMinHeap[T]) push(item T) {
	idx := len(*h)
	item.setHeapIndex(idx)
	*h = append(*h, item)
	h.siftUp(idx)
}

func (h *indexedMinHeap[T]) pop() T {
	return h.removeAt(0)
}

func (h *indexedMinHeap[T]) removeAt(idx int) T {
	old := *h
	last := len(old) - 1
	item := old[idx]
	if idx != last {
		old[idx] = old[last]
		old[idx].setHeapIndex(idx)
	}
	var zero T
	old[last] = zero
	item.setHeapIndex(-1)
	*h = old[:last]
	if idx < len(*h) {
		h.fix(idx)
	}
	return item
}

func (h *indexedMinHeap[T]) fix(idx int) {
	if !h.siftDown(idx) {
		h.siftUp(idx)
	}
}

func (h indexedMinHeap[T]) siftDown(startIdx int) bool {
	n := len(h)
	idx := startIdx
	root := h[idx]
	for {
		left := idx*2 + 1
		if left >= n {
			break
		}
		smallest := left
		smallestNode := h[left]
		if right := left + 1; right < n {
			if rightNode := h[right]; rightNode.heapBefore(smallestNode) {
				smallest = right
				smallestNode = rightNode
			}
		}
		if !smallestNode.heapBefore(root) {
			break
		}
		h[idx] = smallestNode
		smallestNode.setHeapIndex(idx)
		idx = smallest
	}
	if idx > startIdx {
		h[idx] = root
		root.setHeapIndex(idx)
		return true
	}
	return false
}

func (h indexedMinHeap[T]) siftUp(startIdx int) {
	idx := startIdx
	item := h[idx]
	for idx > 0 {
		parentIdx := (idx - 1) / 2
		parentNode := h[parentIdx]
		if !item.heapBefore(parentNode) {
			break
		}
		h[idx] = parentNode
		parentNode.setHeapIndex(idx)
		idx = parentIdx
	}
	if idx != startIdx {
		h[idx] = item
		item.setHeapIndex(idx)
	}
}
