# Тайный Санта

Самостоятельный Go-сервис для жеребьёвки Тайного Санты.

Жеребьёвка выполняется нативным C++20 модулем через C ABI. YASL подключается
как Git submodule в `third_party/yasl`. SQL-схема и миграции находятся в
`go/migrations/`.

Правила простые:

- каждый участник дарит одному человеку и получает подарок от одного человека;
- себя выбрать нельзя;
- исключение `A — B` действует в обе стороны;
- взаимное дарение для остальных пар разрешено.

## Запуск через Docker

Нужны Git, Docker и Docker Compose.

```bash
git submodule update --init third_party/yasl
cp .env.example .env
# Задайте в .env случайное значение POSTGRES_PASSWORD.
docker compose build
docker compose up -d
```

Сайт будет доступен по адресу <http://localhost:5080>.

Миграция запускается отдельной командой. Сервис не меняет схему базы данных при
каждом старте.

### Как пользоваться

1. Зарегистрируйте аккаунты участников.
2. Создайте игру и добавьте email участников. Если организатор участвует,
   добавьте и его email.
3. При необходимости укажите пары исключений, по одной паре в строке.
4. Сохраните состав и запустите жеребьёвку.
5. Каждый участник войдёт под своим аккаунтом и увидит только своего получателя.
6. После закрытия игры результаты больше не открываются.

В текущей версии нет писем, подтверждения email, гостевых приглашений и
восстановления пароля. Email используется как имя аккаунта.

## Сборка без Docker

Нужны Linux, C++20 compiler, CMake 3.20+, Go 1.27.5+ и PostgreSQL.

```bash
git submodule update --init third_party/yasl
cmake -S . -B build -DCMAKE_BUILD_TYPE=Release
cmake --build build -j 2
ctest --test-dir build --output-on-failure
cmake --install build --prefix build-native-prefix
(cd go && PKG_CONFIG_PATH=../build-native-prefix/lib/pkgconfig LD_LIBRARY_PATH=../build-native-prefix/lib go test ./...)
```

После сборки native-библиотека доступна Go через pkg-config и LD_LIBRARY_PATH.

## Go library

The standalone assignment package is `santa/go/santa`. It has no HTTP or database
dependency. Build and install the native library first, then expose its pkg-config
directory and runtime library to cgo:

```bash
cmake -S . -B build-go-native -DCMAKE_BUILD_TYPE=Release -DBUILD_TESTING=OFF
cmake --build build-go-native --target santa_native -j 2
cmake --install build-go-native --prefix /tmp/santa-native
(cd go && PKG_CONFIG_PATH=/tmp/santa-native/lib/pkgconfig LD_LIBRARY_PATH=/tmp/santa-native/lib go test ./...)
```

The native ABI returns `Unsatisfiable` only for a proven impossible graph. Search,
resource, and cancellation outcomes remain distinct. The Go package accepts UUID
participants and pair exclusions; connected pairs do not receive transitive
closure. Explicit exclusion groups are not part of the current library API.

## Logging

The Go service emits structured JSON through `go.uber.org/zap`. Set `LOG_LEVEL`
to a zap level such as `info`, `warn`, or `debug`. Request logs include the
request ID, method, path, status, byte count, and duration. Publish logs include
the actor and game UUIDs, configuration version, status, and duration; passwords,
CSRF values, request keys, seeds, messages, and complete assignments are never
logged.

The native C++ adapter can emit diagnostic lines through YASL's
`yasl::io::err()` without adding a logging dependency. Set
`SANTA_NATIVE_LOG=1` to enable start/finish records containing only snapshot
sizes, budgets, status, attempts, and duration. Native C++ receives dense
snapshot-local indices, so it cannot log external participant identities.

## Проверки

Для полного локального прогона нужна отдельная тестовая база PostgreSQL:

```bash
export SANTA_GO_TEST_DB='postgres://santa:YOUR_PASSWORD@localhost:5432/santa_test'
bash scripts/check.sh
```

HTTP smoke запускается против уже работающего сайта:

```bash
SANTA_TEST_URL=http://localhost:5080 python3 scripts/http-smoke.py
```

Проверки включают C++ core, C ABI, отображение Guid, права доступа, гонки при
публикации, повторные запросы и откат частичной записи.

Публикация одной игры защищена PostgreSQL session advisory lock, поэтому
одновременные запросы из разных replica не выполняют одну и ту же жеребьёвку
параллельно. Дополнительная уникальность `Draws.GameId` защищает commit.

## Развёртывание Go-сервиса в Kubernetes

Для Kubernetes используется Helm-чарт `deploy/helm/santa`.
Образ собирается из `go/Dockerfile`, который включает C++ core, Git submodule
third_party/yasl и `libsanta_native.so`. Требуются внешний PostgreSQL,
Ingress-контроллер и cert-manager с заранее созданным Issuer/ClusterIssuer.
Инструкция оператора находится в `deploy/helm/santa/README.md`.

## Что где находится

- `santa/` — основной сайт;
- `core/` — C++ engine и C ABI;
- `third_party/yasl/` — исходник YASL;
- `scripts/` — smoke-проверки;
- `go/` — HTTP-сервис и библиотека распределений.
