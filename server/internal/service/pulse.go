package service

import (
	"sync"
	"time"
)

// pulseHub 是工作区级变更广播：任何一次数据写入都会推进版本号，并唤醒所有订阅中的
// SSE 连接。它只负责「叫醒」，具体摘要由每条连接按自己的身份重新计算，
// 因此不会把别人的数据广播出去。
//
// 为什么不用推送完整摘要：一次 Update 可能来自任何用户，如果广播里带内容，
// 就必须在写入侧做权限裁剪，容易漏；改成「只推版本号 + 连接侧按身份算」，
// 权限口径天然与 /api/work/pulse 一致。
type pulseHub struct {
	mu      sync.Mutex
	version uint64
	subs    map[int]chan uint64
	nextID  int
	timer   *time.Timer
}

func newPulseHub() *pulseHub {
	return &pulseHub{subs: map[int]chan uint64{}}
}

// Version 返回当前版本号，供摘要接口带上，前端可据此判断是否有变化。
func (h *pulseHub) Version() uint64 {
	if h == nil {
		return 0
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.version
}

// Subscribe 注册一个订阅者，返回只读版本通道与注销函数。
// 通道带 1 个缓冲且投递用非阻塞写：订阅者来不及消费时只丢中间版本，
// 不影响后续唤醒，也不会阻塞写入链路。
func (h *pulseHub) Subscribe() (<-chan uint64, func()) {
	if h == nil {
		ch := make(chan uint64)
		return ch, func() {}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.subs == nil {
		h.subs = map[int]chan uint64{}
	}
	h.nextID++
	id := h.nextID
	ch := make(chan uint64, 1)
	h.subs[id] = ch
	return ch, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		// 只摘除不 close：广播侧在锁外发送，close 会与发送竞争导致 panic。
		// 通道随 map 条目一起被 GC，缓冲为 1 也不会泄漏。
		delete(h.subs, id)
	}
}

// Notify 推进版本号，并合并 120ms 内的连续写入。
// 一次请求里常有多次 Update（写任务 + 写收件箱 + 写审计），
// 合并后前端只收到一次刷新信号，避免页面被连续重绘。
func (h *pulseHub) Notify() {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.version++
	if h.timer != nil {
		h.mu.Unlock()
		return
	}
	h.timer = time.AfterFunc(120*time.Millisecond, h.flush)
	h.mu.Unlock()
}

func (h *pulseHub) flush() {
	h.mu.Lock()
	h.timer = nil
	version := h.version
	subs := make([]chan uint64, 0, len(h.subs))
	for _, ch := range h.subs {
		subs = append(subs, ch)
	}
	h.mu.Unlock()
	for _, ch := range subs {
		select {
		case ch <- version:
		default:
		}
	}
}
