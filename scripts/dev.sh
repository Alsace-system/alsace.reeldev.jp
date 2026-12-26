#!/usr/bin/env bash
# ローカル動作チェック用: API(Go) と web(Astro) をまとめて起動する。
#
#   ./scripts/dev.sh              API + web を起動(Ctrl+C で両方停止)
#   ./scripts/dev.sh --api-only   API だけ起動
#   ./scripts/dev.sh --web-only   web だけ起動(API は別途起動しておく)
#   ./scripts/dev.sh --reset-secrets
#                                 .env.local を作り直す(管理者パスワードが変わる)
#
# ポートは API_PORT / WEB_PORT で変更できる(既定 8080 / 4321)。
# 前提: go / node / pnpm が PATH にあること。
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

API_PORT="${API_PORT:-8080}"
WEB_PORT="${WEB_PORT:-4321}"
ENV_FILE="$ROOT/.env.local"
START_API=1
START_WEB=1
RESET_SECRETS=0

for arg in "$@"; do
  case "$arg" in
    --api-only) START_WEB=0 ;;
    --web-only) START_API=0 ;;
    --reset-secrets) RESET_SECRETS=1 ;;
    -h|--help)
      sed -n '2,11p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'
      exit 0
      ;;
    *)
      echo "不明な引数: $arg(--help を参照)" >&2
      exit 2
      ;;
  esac
done

die() { echo "エラー: $*" >&2; exit 1; }

require() {
  command -v "$1" >/dev/null 2>&1 || die "$1 が見つかりません。$2"
}

# WSL で Windows 側の node/pnpm(/mnt/c/... や *.exe)を掴むと、サーバーは
# Windows 側の 127.0.0.1 で待ち受けるため、ブラウザ(Windows)からは開けても
# WSL 側の curl からは接続できないことがある。原因が分かるよう先に警告する。
warn_if_windows_binary() {
  local path
  path="$(command -v "$1" 2>/dev/null || true)"
  case "$path" in
    /mnt/[a-z]/*|*.exe)
      echo "警告: $1 は Windows 側の実行ファイルです($path)。" >&2
      echo "  WSL から 127.0.0.1 で接続できないことがあります。WSL 側に $1 を入れるか、Windows 側で scripts/dev.ps1 を使ってください。" >&2
      return 0
      ;;
  esac
  return 1
}

port_in_use() {
  (exec 3<>"/dev/tcp/127.0.0.1/$1") 2>/dev/null
}

# --- 前提チェック -----------------------------------------------------------
require curl "起動確認に使うため curl をインストールしてください。"
API_WINDOWS=0
WEB_WINDOWS=0
if [ "$START_API" = 1 ]; then
  require go "Go をインストールして PATH を通してください。"
  if warn_if_windows_binary go; then API_WINDOWS=1; fi
  port_in_use "$API_PORT" && die "ポート $API_PORT は使用中です。既に API が起動していないか確認するか、API_PORT を変えてください。"
fi
PNPM=""
if [ "$START_WEB" = 1 ]; then
  require node "Node.js をインストールして PATH を通してください。"
  if warn_if_windows_binary node; then WEB_WINDOWS=1; fi
  if command -v pnpm >/dev/null 2>&1; then
    PNPM="pnpm"
    if warn_if_windows_binary pnpm; then WEB_WINDOWS=1; fi
  elif command -v corepack >/dev/null 2>&1; then
    PNPM="corepack pnpm"
    if warn_if_windows_binary corepack; then WEB_WINDOWS=1; fi
  else
    die "pnpm が見つかりません。corepack enable するか pnpm をインストールしてください。"
  fi
  port_in_use "$WEB_PORT" && die "ポート $WEB_PORT は使用中です。既に web が起動していないか確認するか、WEB_PORT を変えてください。"
  if [ ! -d node_modules ]; then
    echo "依存をインストールします(pnpm install)..."
    $PNPM install
  fi
fi

# --- ローカル用シークレット(.env.local、gitignore 済み) --------------------
# 初回だけ自動生成する。管理者パスワードは後から見返せるよう、
# ローカル専用ファイルの中にコメントとして残す(本番の資格情報には使わない)。
if [ "$START_API" = 1 ]; then
  if [ "$RESET_SECRETS" = 1 ] && [ -f "$ENV_FILE" ]; then
    mv "$ENV_FILE" "$ENV_FILE.bak.$(date +%Y%m%d%H%M%S)"
    echo ".env.local を退避しました。新しい管理者パスワードを生成します。"
  fi
  if [ ! -f "$ENV_FILE" ]; then
    require go "Go をインストールして PATH を通してください。"
    echo "ローカル確認用の資格情報を生成します(.env.local)..."
    tmp_out="$(mktemp)"; tmp_err="$(mktemp)"
    trap 'rm -f "$tmp_out" "$tmp_err"' EXIT
    (cd apps/api && go run ./cmd/alsace-api secrets init -format env >"$tmp_out" 2>"$tmp_err")
    password="$(sed -n 's/.*管理者パスワード : //p' "$tmp_err" | head -n1)"
    cat "$tmp_out" >"$ENV_FILE"
    if [ -n "$password" ]; then
      printf '# ローカル確認用の管理者パスワード(このファイルは gitignore 済み。本番には使わない): %s\n' "$password" >>"$ENV_FILE"
    fi
    chmod 600 "$ENV_FILE" 2>/dev/null || true
    rm -f "$tmp_out" "$tmp_err"; trap - EXIT
  fi

  # .env.local を読み込む。パスワードハッシュに $ が含まれるため source はせず、
  # KEY=VALUE をそのまま export する。
  while IFS= read -r line || [ -n "$line" ]; do
    case "$line" in ''|'#'*) continue ;; *'='*) ;; *) continue ;; esac
    key="${line%%=*}"
    value="${line#*=}"
    export "$key=$value"
  done <"$ENV_FILE"
  ADMIN_PASSWORD="$(sed -n 's/^# ローカル確認用の管理者パスワード.*: //p' "$ENV_FILE" | head -n1)"
fi

export ADDR=":$API_PORT"
export DB_PATH="${DB_PATH:-$ROOT/data/alsace.db}"
# localhost は ::1 に解決されて待ち受け(IPv4)と食い違う環境があるため、
# 待ち受け・起動確認・表示URLはすべて 127.0.0.1 に統一する。
export API_BASE_URL="http://127.0.0.1:$API_PORT"
mkdir -p "$(dirname "$DB_PATH")"

# --- 起動 -------------------------------------------------------------------
API_PID=""; WEB_PID=""
kill_tree() { # go run / pnpm の子プロセスごと止める
  local pid="$1" child
  if command -v pgrep >/dev/null 2>&1; then
    for child in $(pgrep -P "$pid" 2>/dev/null || true); do
      kill_tree "$child"
    done
  fi
  kill "$pid" 2>/dev/null || true
}
cleanup() {
  trap - INT TERM EXIT
  [ -n "$WEB_PID" ] && kill_tree "$WEB_PID"
  [ -n "$API_PID" ] && kill_tree "$API_PID"
  wait 2>/dev/null || true
}
trap cleanup INT TERM EXIT

probe_http() { # $1=ポート $2=パス。HTTP 応答が返れば(ステータスを問わず)成功
  local host code
  # 待ち受けが IPv4/IPv6 のどちらでも拾えるよう 3 通り試す。
  # --noproxy で http_proxy 環境変数に吸われないようにする。
  # 接続できても応答が返らない場合に curl が無限に待たないよう
  # 1 回ごとの確認にもタイムアウトを付ける。
  for host in 127.0.0.1 '[::1]' localhost; do
    code="$(curl -sS --noproxy '*' --connect-timeout 2 --max-time 3 \
      -o /dev/null -w '%{http_code}' "http://$host:$1$2" 2>/dev/null)" || code=""
    if [ -n "$code" ] && [ "$code" != "000" ]; then
      return 0
    fi
  done
  return 1
}

wait_http() { # $1=名前 $2=PID $3=ポート $4=パス $5=待ち秒数(既定60)
  local timeout="${5:-60}"
  local deadline=$((SECONDS + timeout))
  while [ "$SECONDS" -lt "$deadline" ]; do
    if probe_http "$3" "$4"; then
      return 0
    fi
    kill -0 "$2" 2>/dev/null || die "$1 が起動に失敗しました。上のログを確認してください。"
    sleep 0.5
  done
  # プロセスが生きているのに確認だけ失敗する環境がある
  # (例: WSL で Windows 側の node を掴み、ブラウザからは開けるのに
  # WSL 側の curl からは届かない)。動いているサーバーを巻き添えで
  # 止めないよう、警告して継続する。
  if kill -0 "$2" 2>/dev/null; then
    echo "警告: $1 の起動確認(http://127.0.0.1:$3$4)が $timeout 秒以内に成功しませんでしたが、プロセスは動いています。" >&2
    echo "  ブラウザで開ける場合はそのまま使えます(Ctrl+C で停止)。開けない場合は上のログを確認してください。" >&2
    return 0
  fi
  die "$1 が起動に失敗しました。上のログを確認してください。"
}

if [ "$START_API" = 1 ]; then
  echo "API を起動します(http://127.0.0.1:$API_PORT)..."
  (cd apps/api && exec go run ./cmd/alsace-api) &
  API_PID=$!
  api_wait=60; if [ "$API_WINDOWS" = 1 ]; then api_wait=10; fi
  wait_http "API" "$API_PID" "$API_PORT" "/healthz" "$api_wait"
fi

if [ "$START_WEB" = 1 ]; then
  echo "web を起動します(http://127.0.0.1:$WEB_PORT)..."
  # shellcheck disable=SC2086
  $PNPM --filter web exec astro dev --port "$WEB_PORT" --host 127.0.0.1 &
  WEB_PID=$!
  web_wait=60; if [ "$WEB_WINDOWS" = 1 ]; then web_wait=10; fi
  wait_http "web" "$WEB_PID" "$WEB_PORT" "/" "$web_wait"
fi

echo
echo "起動しました。Ctrl+C で停止します。"
[ "$START_WEB" = 1 ] && echo "  公開サイト : http://127.0.0.1:$WEB_PORT/"
if [ "$START_API" = 1 ]; then
  echo "  管理画面   : http://127.0.0.1:$API_PORT/admin/"
  if [ -n "${ADMIN_PASSWORD:-}" ]; then
    echo "  管理者パスワード: $ADMIN_PASSWORD"
  else
    echo "  管理者パスワード: .env.local 生成時に表示されたもの(不明なら --reset-secrets で作り直し)"
  fi
  echo "  API        : http://127.0.0.1:$API_PORT/api/v1/ (health: /healthz)"
fi
echo

# どちらかが落ちたら、もう一方も止めて終了する。
set +e
if [ -n "$API_PID" ] && [ -n "$WEB_PID" ]; then
  wait -n "$API_PID" "$WEB_PID"
elif [ -n "$API_PID" ]; then
  wait "$API_PID"
else
  wait "$WEB_PID"
fi
status=$?
set -e
echo "プロセスが終了しました(exit=$status)。残りを停止します。"
exit "$status"
