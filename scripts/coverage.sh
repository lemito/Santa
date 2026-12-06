#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
native_prefix="$PWD/build-native-prefix"
go_cmd="${GO:-$(command -v go)}"
if [[ "$go_cmd" == /snap/bin/go && -x /snap/go/current/bin/go ]]; then go_cmd=/snap/go/current/bin/go; fi

artifact_dir="${SANTA_ARTIFACT_DIR:-artifacts/coverage}"
mkdir -p "$artifact_dir"

cmake -S . -B build-coverage -DBUILD_TESTING=ON -DCMAKE_BUILD_TYPE=Debug -DSANTA_COVERAGE=ON
cmake --build build-coverage -j2
ctest --test-dir build-coverage --output-on-failure
cmake --install build-coverage --prefix "$native_prefix"
if command -v llvm-cov >/dev/null 2>&1; then
  : > "$artifact_dir/cpp.txt"
  total_lines=0
  covered_lines=0
  for gcda in \
    build-coverage/CMakeFiles/santa_core.dir/core/src/engine.cpp.gcda \
    build-coverage/CMakeFiles/santa_core.dir/core/src/random_linux.cpp.gcda \
    build-coverage/CMakeFiles/santa_native.dir/core/src/abi.cpp.gcda; do
    report=$(llvm-cov gcov "$gcda" 2>/dev/null)
    printf '%s\n' "$report" | awk '/^File .*\/core\/src\// { file=$0 } /^Lines executed:/ && file != "" { print file; print; file="" }' >> "$artifact_dir/cpp.txt"
    read -r covered total <<< "$(printf '%s\n' "$report" | awk '/^File .*\/core\/src\// { wanted=1; next } wanted && /^Lines executed:/ { split($0,a," "); split(a[2],b,":"); split(b[2],p,"%"); print p[1], a[4]; exit }')"
    if [[ -n "${covered:-}" && -n "${total:-}" ]]; then
      covered_lines=$(awk -v a="$covered_lines" -v p="$covered" -v n="$total" 'BEGIN { printf "%.0f", a + p*n/100 }')
      total_lines=$((total_lines + total))
    fi
  done
  if (( total_lines > 0 )); then
    cpp_percent=$(awk -v c="$covered_lines" -v t="$total_lines" 'BEGIN { printf "%.2f", 100*c/t }')
    printf 'C++ core/native line coverage: %s%% (%d/%d)\n' "$cpp_percent" "$covered_lines" "$total_lines" | tee -a "$artifact_dir/cpp.txt"
    awk -v value="$cpp_percent" 'BEGIN { if (value < 95) exit 1 }' || {
      echo "C++ core/native coverage is below 95%" >&2
      exit 1
    }
  fi
elif command -v gcov >/dev/null 2>&1; then
  gcda_files=$(find build-coverage/CMakeFiles/santa_core.dir -name '*.gcda' -print)
  [[ -n "$gcda_files" ]] && gcov -b -c $gcda_files > "$artifact_dir/cpp.txt"
fi

if command -v go >/dev/null 2>&1; then
  unit_profile="$artifact_dir/go.unit.coverprofile"
  (cd go && env -u SANTA_TEST_DB PKG_CONFIG_PATH="$native_prefix/lib/pkgconfig" LD_LIBRARY_PATH="$native_prefix/lib" "$go_cmd" test ./... -covermode=atomic -coverpkg=./... -coverprofile="../$unit_profile")
  profiles=("$unit_profile")
  if [[ -n "${SANTA_GO_TEST_DB:-}" ]]; then
    e2e_profile="$artifact_dir/go.e2e.coverprofile"
    (cd go && SANTA_TEST_DB="$SANTA_GO_TEST_DB" PKG_CONFIG_PATH="$native_prefix/lib/pkgconfig" LD_LIBRARY_PATH="$native_prefix/lib" "$go_cmd" test ./internal/httpapi -run '^TestProductionHTTPPath$' -count=1 -covermode=atomic -coverpkg=./... -coverprofile="../$e2e_profile")
    profiles+=("$e2e_profile")
  fi
  python3 scripts/merge-coverprofiles.py "$artifact_dir/go.coverprofile" "${profiles[@]}"
  (cd go && "$go_cmd" tool cover -func="../$artifact_dir/go.coverprofile" > "../$artifact_dir/go.txt")
  : > "$artifact_dir/go-critical.txt"
  for package in ./santa ./internal/config; do
    report=$(cd go && env -u SANTA_TEST_DB PKG_CONFIG_PATH="$native_prefix/lib/pkgconfig" LD_LIBRARY_PATH="$native_prefix/lib" "$go_cmd" test -cover "$package")
    percent=$(printf '%s\n' "$report" | awk '/coverage:/ { gsub(/%/,"",$5); print $5; exit }')
    printf '%s %s%%\n' "$package" "$percent" | tee -a "$artifact_dir/go-critical.txt"
    awk -v value="$percent" 'BEGIN { if (value < 95) exit 1 }' || {
      echo "Go critical package coverage is below 95%: $package" >&2
      exit 1
    }
  done
fi
