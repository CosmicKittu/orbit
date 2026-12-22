#!/bin/sh
# Tries the app on a running emulator against a throwaway Orbit on this
# computer. SAMPLE DATA only. Needs adb, curl, jq, bin/orbit and both APKs.
set -eu
cd "$(dirname "$0")/.."
home=$(mktemp -d)
api=http://127.0.0.1:4797/api/v1
HOME="$home" ORBIT_LISTEN=127.0.0.1:4797 ORBIT_DATA_DIR="$home/data" ./bin/orbit daemon >"$home/log" 2>&1 &
daemon=$!
trap 'kill $daemon; rm -rf "$home"' EXIT
send() { curl -fsS -X "$1" -H 'Content-Type: application/json' -d "$3" "$api$2"; }
for _ in $(seq 50); do curl -fsS "$api/status" >/dev/null 2>&1 && break; sleep 0.2; done
send PATCH /settings '{"phone_sync":true}' >/dev/null
send POST /focus '{"title":"Write the lab report","minutes":60}' >/dev/null
# From inside the emulator, 10.0.2.2 is this computer.
link=$(send POST /devices/code '{"kind":"phone"}' | jq -r .link | sed -E 's/(&u=)[^&]*/\1https%3A%2F%2F10.0.2.2%3A4748/')

adb install -r android/app/build/outputs/apk/debug/app-debug.apk
adb install -r android/app/build/outputs/apk/androidTest/debug/app-debug-androidTest.apk
adb shell am instrument -w -e link "'$(printf %s "$link" | jq -sRr @uri)'" app.orbit.test/androidx.test.runner.AndroidJUnitRunner | tee "$home/result"
mkdir -p android/app/build/pictures
for p in 1-start 2-today 3-pause; do adb exec-out run-as app.orbit cat "files/$p.png" >"android/app/build/pictures/$p.png" || true; done
if ! grep -q '^OK (1 test)' "$home/result"; then
  adb shell dumpsys activity services app.orbit | head -30
  adb logcat -d -t 600 | grep -iE 'orbit|AndroidRuntime' | tail -60
  exit 1
fi

curl -fsS "$api/captures" | grep -q 'Written before pairing'
curl -fsS "$api/captures" | grep -q 'Written on the phone'
curl -fsS "$api/timeline" | jq -e '.phone.went_back == 1 and .phone.opened == 1 and .phone.pickups >= 0' >/dev/null
echo 'The phone and Orbit agree.'
