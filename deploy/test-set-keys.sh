#!/usr/bin/env bash
# Tests farmexc-set-keys (from bootstrap.sh) against a scratch env file, in test mode (no restart,
# no live calls). Usage: bash deploy/test-set-keys.sh
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
awk "/<<'SETKEYS'/{f=1;next}/^SETKEYS$/{f=0}f" "$here/bootstrap.sh" > "$work/set-keys"
env="$work/env"
printf 'POSTGRES_PASSWORD=pw=with=equals\nFARMEXC_JWT_SECRET=s3cret\n' > "$env"
run() { FARMEXC_ENV_FILE="$env" FARMEXC_SET_KEYS_TEST=1 bash "$work/set-keys" "$@"; }
fail() { echo "FAIL: $*"; echo "--- env:"; cat "$env"; exit 1; }
val() { awk -v k="$1" 'index($0, k "=") == 1 { v = substr($0, length(k) + 2) } END { print v }' "$env"; }

# 1. Nothing entered: stays off, other settings untouched.
printf '\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n' | run > "$work/out1"
[[ $(val FARMEXC_PARTNERS) == off ]] || fail "no keys must leave partners off"
grep -q "partner connectors stay off" "$work/out1" || fail "no-keys message"
[[ $(val POSTGRES_PASSWORD) == pw=with=equals ]] || fail "other settings must be kept"

# 2. Maersk T&T key and Terminal49 key; a bad value is refused and asked again.
printf 'maersk-key-123\n\n\nbad key with spaces\nt49_KEY.abc\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n' | run > "$work/out2"
[[ $(val FARMEXC_PARTNERS) == live ]] || fail "keys must switch partners on"
[[ $(val FARMEXC_DCSA_TNT_KEY) == maersk-key-123 ]] || fail "T&T key"
[[ $(val FARMEXC_DCSA_TNT_URL) == https://api.maersk.com/track-and-trace-private ]] || fail "T&T url"
[[ $(val FARMEXC_DCSA_TNT_KEY_HEADER) == Consumer-Key ]] || fail "T&T header"
[[ $(val FARMEXC_TRACKING_KEY) == t49_KEY.abc ]] || fail "Terminal49 key"
grep -q "does not look like a key" "$work/out2" || fail "bad value must be refused"
grep -q "maersk-key-123" "$work/out2" && fail "secrets must not be echoed"
[[ $(stat -c %a "$env") == 600 ]] || fail "env file must be 0600"

# 3. Enter keeps everything; '-' clears the Terminal49 key; each key appears once.
printf '\n\n\n-\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n' | run > /dev/null
[[ $(val FARMEXC_DCSA_TNT_KEY) == maersk-key-123 ]] || fail "Enter must keep the key"
[[ -z $(val FARMEXC_TRACKING_KEY) ]] || fail "'-' must clear the key"
[[ $(grep -c '^FARMEXC_DCSA_TNT_KEY=' "$env") == 1 ]] || fail "duplicate lines"
[[ $(val FARMEXC_PARTNERS) == live ]] || fail "still live with the Maersk key"

# 4. Clearing the last key switches off and removes the T&T URL; --off switches off.
printf -- '-\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n' | run > /dev/null
[[ $(val FARMEXC_PARTNERS) == off && -z $(val FARMEXC_DCSA_TNT_URL) ]] || fail "clearing all keys must switch off"
printf 'k2\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n' | run > /dev/null
run --off > /dev/null
[[ $(val FARMEXC_PARTNERS) == off && $(val FARMEXC_DCSA_TNT_KEY) == k2 ]] || fail "--off keeps keys, switches off"
[[ $(val FARMEXC_JWT_SECRET) == s3cret ]] || fail "other settings must be kept"

# 5. Farm data keys alone: partners stay off, the tokens are saved, the engine is restarted.
printf -- '-\n\n\n\n\n\n\ntn-token_1\nAIzaKey-2\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n' | run > "$work/out5"
[[ $(val FARMEXC_PARTNERS) == off ]] || fail "farm data keys must not switch partners on"
[[ $(val FARMEXC_TOMORROWNOW_TOKEN) == tn-token_1 && $(val FARMEXC_GOOGLE_ALU_KEY) == AIzaKey-2 ]] || fail "farm data keys"
grep -q "no restart" "$work/out5" || fail "farm data keys must restart the engine"
grep -q "tn-token_1" "$work/out5" && fail "secrets must not be echoed"
# 6. Official market data keys alone: saved, engine restarted, partners stay off.
printf -- '\n\n\n\n\n\n\n-\n-\nnass-KEY1\nfas_key.2\nin-key-3\nmmn-key-4\nkamis-key-5\nkamisid\n\n\n\n\n\n\n\n\n' | run > "$work/out6"
[[ $(val FARMEXC_USDA_NASS_KEY) == nass-KEY1 && $(val FARMEXC_USDA_FAS_KEY) == fas_key.2 && $(val FARMEXC_DATA_GOV_IN_KEY) == in-key-3 && $(val FARMEXC_USDA_MMN_KEY) == mmn-key-4 && $(val FARMEXC_KAMIS_KEY) == kamis-key-5 && $(val FARMEXC_KAMIS_ID) == kamisid ]] || fail "official data keys"
[[ $(val FARMEXC_PARTNERS) == off && -z $(val FARMEXC_TOMORROWNOW_TOKEN) ]] || fail "official keys alone"
grep -q "no restart" "$work/out6" || fail "official keys must restart the engine"
grep -q "nass-KEY1" "$work/out6" && fail "secrets must not be echoed"
# 7. WhatsApp keys alone: saved, a verify token is generated once, the engine is restarted.
printf -- '\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n+447700900123\n1234567890\nEAAGtoken.1\nappsecret9\n\n\n\n\n' | run > "$work/out7"
[[ $(val FARMEXC_WHATSAPP_NUMBER) == +447700900123 && $(val FARMEXC_WHATSAPP_PHONE_ID) == 1234567890 ]] || fail "whatsapp number and id"
[[ $(val FARMEXC_WHATSAPP_TOKEN) == EAAGtoken.1 && $(val FARMEXC_WHATSAPP_APP_SECRET) == appsecret9 ]] || fail "whatsapp secrets"
vt=$(val FARMEXC_WHATSAPP_VERIFY_TOKEN)
[[ $vt =~ ^[0-9a-f]{48}$ ]] || fail "verify token must be generated"
grep -q "no restart" "$work/out7" || fail "whatsapp keys must restart the engine"
grep -q "EAAGtoken.1" "$work/out7" && fail "secrets must not be echoed"
printf -- '\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n' | run > /dev/null
[[ $(val FARMEXC_WHATSAPP_VERIFY_TOKEN) == "$vt" ]] || fail "verify token must stay the same"
# 8. The price cross-check key (last question) is saved and not echoed.
printf -- '\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\nawp_key.9\n\n\n\n' | run > "$work/out8"
[[ $(val FARMEXC_AWP_KEY) == awp_key.9 ]] || fail "cross-check key"
grep -q "awp_key.9" "$work/out8" && fail "secrets must not be echoed"
# 9. The assistant key (paid API) alone: saved, not echoed, engine restarted; model and cap kept.
printf -- '\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\n\nsk-ant-api03-Ab_c9\nclaude-haiku-5-5\n2.5\n' | run > "$work/out9"
[[ $(val FARMEXC_ANTHROPIC_KEY) == sk-ant-api03-Ab_c9 && $(val FARMEXC_ASSISTANT_MODEL) == claude-haiku-5-5 && $(val FARMEXC_ASSISTANT_DAILY_USD) == 2.5 ]] || fail "assistant settings"
grep -q "no restart" "$work/out9" || fail "assistant key must restart the engine"
grep -q "sk-ant-api03" "$work/out9" && fail "secrets must not be echoed"
echo "farmexc-set-keys: all checks passed"
