// Package gotune：控制服务与它拉起的 Go 程序（内核、tailscaled）的 GC 参数。
//
// 缺省值按 docs/perf.md 的实测定：内核与 tailscaled 调 GC 几乎省不下内存（常驻的大头不在堆上），软上限设低了
// 反而让 GC 空转、CPU 翻好几倍（实测 64MiB 时 400 条连接的 CPU 是 8 倍）——所以它们不设缺省，只留给用户按需覆盖；
// 控制服务 GOGC=50 空闲时省一点（GOGC=50 + 24MiB 实测 17.4 → 14.7MB），几乎不花 CPU、不会空转。优先级：
//
//	MEOWX_<名>_GOGC / MEOWX_<名>_GOMEMLIMIT   单独给某个子进程（名 = CORE / TAILSCALE / AGENT），优先
//	GOGC / GOMEMLIMIT（compose 里设的）        容器级：设了就原样继承，这里不覆盖
//	都没设                                      用 Defaults
//
// GOMEMLIMIT 是软上限：堆接近它时 GC 更勤，超过也不会被杀；写 off 关掉。
package gotune

import (
	"os"
	"runtime/debug"
	"strconv"
	"strings"
)

// Params：一组 GC 参数（空串 = 不设，用 Go 自己的缺省）
type Params struct {
	GOGC       string
	GOMEMLIMIT string
}

// Defaults：各子进程的缺省（docs/perf.md）
var Defaults = map[string]Params{
	"CORE":      {},
	"TAILSCALE": {},
	"AGENT":     {GOGC: "50"},
}

// Resolve：按优先级算出这个子进程该用的值；getenv 测试里换掉
func Resolve(name string, getenv func(string) string) Params {
	d := Defaults[name]
	pick := func(key, def string) string {
		if v := strings.TrimSpace(getenv("MEOWX_" + name + "_" + key)); v != "" {
			return v
		}
		if strings.TrimSpace(getenv(key)) != "" {
			return "" // 容器级设了：子进程自己会继承，不再写一遍
		}
		return def
	}
	return Params{GOGC: pick("GOGC", d.GOGC), GOMEMLIMIT: pick("GOMEMLIMIT", d.GOMEMLIMIT)}
}

// Env：追加到子进程环境变量里的几项（后写的覆盖先写的：exec 取同名的最后一个）
func Env(name string) []string {
	p := Resolve(name, os.Getenv)
	var out []string
	if p.GOGC != "" {
		out = append(out, "GOGC="+p.GOGC)
	}
	if p.GOMEMLIMIT != "" {
		out = append(out, "GOMEMLIMIT="+p.GOMEMLIMIT)
	}
	return out
}

// ApplySelf：控制服务自己（进程已经起来了，环境变量里的 GOGC / GOMEMLIMIT 运行时已读过，只在没设时补上缺省）
func ApplySelf() {
	p := Resolve("AGENT", os.Getenv)
	if os.Getenv("GOGC") == "" && p.GOGC != "" {
		if strings.EqualFold(p.GOGC, "off") {
			debug.SetGCPercent(-1)
		} else if n, err := strconv.Atoi(p.GOGC); err == nil {
			debug.SetGCPercent(n)
		}
	}
	if os.Getenv("GOMEMLIMIT") == "" && p.GOMEMLIMIT != "" {
		if n, ok := ParseBytes(p.GOMEMLIMIT); ok {
			debug.SetMemoryLimit(n)
		}
	}
}

// ParseBytes：GOMEMLIMIT 的写法（数字 + B / KiB / MiB / GiB / TiB，off = 不限）
func ParseBytes(s string) (int64, bool) {
	s = strings.TrimSpace(s)
	if strings.EqualFold(s, "off") {
		return 1<<63 - 1, true
	}
	units := []struct {
		suf string
		mul int64
	}{{"TiB", 1 << 40}, {"GiB", 1 << 30}, {"MiB", 1 << 20}, {"KiB", 1 << 10}, {"B", 1}}
	mul := int64(1)
	for _, u := range units {
		if strings.HasSuffix(s, u.suf) {
			s, mul = strings.TrimSuffix(s, u.suf), u.mul
			break
		}
	}
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil || n < 0 {
		return 0, false
	}
	return n * mul, true
}
