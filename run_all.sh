#!/usr/bin/env bash
# run_all.sh — 运行全部 Lua 测试脚本并按结果+耗时评分（0-100）
# 用法：
#   ./run_all.sh            # 默认用仓库自带 bin/lua
#   ./run_all.sh lua        # 用 PATH 中的 lua（跟随环境，可测不同版本）
#   ./run_all.sh lua5.4     # 任意命令名或绝对路径
#   LUA=lua5.3 ./run_all.sh # 等价：环境变量 LUA 指定解释器
# 依赖：bash, awk；可选：python3（用于耗时预估，无则用固定基准）

set -u

ROOT="$(cd "$(dirname "$0")" && pwd)"

# 选择 Lua 解释器：参数优先，其次环境变量 LUA，最后仓库自带 bin/lua
if [ $# -ge 1 ]; then
  LUA="$1"; shift
elif [ -n "${LUA:-}" ]; then
  :
else
  LUA="$ROOT/bin/lua"
fi
TESTS_DIR="$ROOT/tests"

# 校验解释器可用，尽早报错
if ! command -v "$LUA" >/dev/null 2>&1; then
  echo "错误：找不到 Lua 解释器 '$LUA'" >&2
  echo "用法：./run_all.sh [lua命令或路径]   或   LUA=lua5.3 ./run_all.sh" >&2
  exit 2
fi

# 基准（毫秒）：Lua 解释器启动+运行约 0.01s，取 20ms 作为单脚本目标耗时
BASE_MS=20

# 颜色（无 TTY 时自动禁用）
if [ -t 1 ]; then
  RED='\033[31m'; GREEN='\033[32m'; YELLOW='\033[33m'; CYAN='\033[36m'; RESET='\033[0m'
else
  RED=''; GREEN=''; YELLOW=''; CYAN=''; RESET=''
fi

now_ns() {
  if date +%s%N >/dev/null 2>&1 && [ "$(date +%s%N | wc -c)" -ge 10 ]; then
    date +%s%N
  elif command -v python3 >/dev/null 2>&1; then
    python3 -c 'import time; print(int(time.time()*1_000_000_000))'
  else
    echo $(( $(date +%s) * 1000000000 ))
  fi
}

PASS=0; FAIL=0; TOTAL_NS=0
declare -a RESULTS=()

echo -e "${CYAN}=== Lua 测试套件评分 ===${RESET}"
echo "Lua: $($LUA -v 2>&1)"
echo ""

for f in "$TESTS_DIR"/*.lua; do
  name="$(basename "$f")"
  t0=$(now_ns)
  out=$("$LUA" "$f" 2>&1); rc=$?
  t1=$(now_ns)
  ms=$(( (t1 - t0) / 1000000 ))
  TOTAL_NS=$(( TOTAL_NS + (t1 - t0) ))
  if [ $rc -eq 0 ]; then
    PASS=$((PASS+1))
    printf "${GREEN}[PASS]${RESET} %-28s %6d ms\n" "$name" "$ms"
    RESULTS+=("$name|PASS|$ms")
  else
    FAIL=$((FAIL+1))
    printf "${RED}[FAIL]${RESET} %-28s %6d ms\n" "$name" "$ms"
    echo "$out" | sed 's/^/       /'
    RESULTS+=("$name|FAIL|$ms")
  fi
done

TOTAL_MS=$(( TOTAL_NS / 1000000 ))

echo ""
echo -e "${CYAN}--- 统计 ---${RESET}"
echo "通过: $PASS  失败: $FAIL  总耗时: ${TOTAL_MS} ms"

# 评分：60 分通过率 + 20 分速度 + 10 分稳定性 + 10 分覆盖
pass_score=$(( PASS * 60 / (PASS + FAIL) ))

avg_ms=0
if [ "$((PASS + FAIL))" -gt 0 ]; then
  avg_ms=$(( TOTAL_MS / (PASS + FAIL) ))
fi
speed_score=$(( 20 - (avg_ms * 20 / BASE_MS) ))
[ "$speed_score" -lt 0 ] && speed_score=0
[ "$speed_score" -gt 20 ] && speed_score=20

if [ "$PASS" -gt 0 ]; then
  var_ms=0
  for r in "${RESULTS[@]}"; do
    v="${r##*|}"; d=$(( v - avg_ms )); [ "$d" -lt 0 ] && d=$(( -d ))
    var_ms=$(( var_ms + d ))
  done
  var_ms=$(( var_ms / PASS ))
  stab_score=$(( 10 - (var_ms * 10 / 50) ))   # 50ms 以上波动扣完
else
  stab_score=0
fi
[ "$stab_score" -lt 0 ] && stab_score=0
[ "$stab_score" -gt 10 ] && stab_score=10

coverage_score=$(( 10 - FAIL ))

SCORE=$(( pass_score + speed_score + stab_score + coverage_score ))
[ "$SCORE" -lt 0 ] && SCORE=0
[ "$SCORE" -gt 100 ] && SCORE=100

echo ""
echo -e "${CYAN}--- 评分明细 ---${RESET}"
echo "通过率 ($PASS/$((PASS+FAIL))): ${pass_score}/60"
echo "平均耗时 (${avg_ms}ms, 基准 ${BASE_MS}ms): ${speed_score}/20"
echo "稳定性 (平均偏差 ${var_ms}ms): ${stab_score}/10"
echo "失败扣分: -${FAIL} -> 覆盖 ${coverage_score}/10"

if [ "$SCORE" -ge 90 ]; then color=$GREEN; grade="优秀";
elif [ "$SCORE" -ge 70 ]; then color=$GREEN; grade="良好";
elif [ "$SCORE" -ge 50 ]; then color=$YELLOW; grade="一般";
else color=$RED; grade="需修复"; fi

echo ""
echo -e "${color}总分: ${SCORE}/100  (${grade})${RESET}"

[ "$FAIL" -eq 0 ]
