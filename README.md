# agy-cliproxyapi-by-refresh-token

Утилита на Go превращает Google refresh token Antigravity в JSON для CLIProxyAPI, в сохранённый аккаунт Orca или во вход Antigravity CLI (`agy`).

После обмена refresh token на access token утилита получает email через Google UserInfo.

- Для CLIProxyAPI она определяет `project_id` через `loadCodeAssist` и при необходимости выполняет `onboardUser`. JSON содержит `access_token`, `refresh_token`, `expires_in`, `timestamp`, `expired`, `email` и `project_id`.
- Для Orca и `agy` она готовит вход личного аккаунта Google в формате `agy` с методом `consumer`, email, токенами и сроком действия.

Кроме стандартной библиотеки Go утилита использует только [go-keyring](https://github.com/zalando/go-keyring) — для режима `--agy` на хостах, где `agy` хранит вход в системном хранилище ключей. На Linux и macOS она создаёт файлы с правами `0600`.

## Готовые сборки

Архивы для macOS arm64/amd64, Linux arm64/amd64 и Windows amd64 публикуются в [GitHub Releases](https://github.com/andreeyka/agy-cliproxyapi-by-refresh-token/releases). Для проверки целостности к каждому релизу прикладывается `SHA256SUMS`. Go для запуска готового бинарника не нужен.

## Сборка

Для сборки нужен Go 1.22 или новее. Для запуска готового бинарника Go не нужен.

```bash
make build
```

Бинарник появится в `dist/agy-cliproxyapi-by-refresh-token`.

Без Make:

```bash
mkdir -p dist
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" \
  -o dist/agy-cliproxyapi-by-refresh-token .
```

## Использование

Для выбора в терминале задайте токен и запустите утилиту.

```bash
export ANTIGRAVITY_REFRESH_TOKEN='1//...'
./dist/agy-cliproxyapi-by-refresh-token
```

Меню предложит один из трёх режимов: **1. CLIProxyAPI** (Enter), **2. добавление в Orca** или **3. установка прямо в `agy`**.

### Режимы и флаги

Режим выбирается одним флагом. Два режима сразу указать нельзя.

| Режим | Что делает | Доп. флаги |
| --- | --- | --- |
| `--cpa` | Создаёт `antigravity-<email>.json` для `auth-dir` CLIProxyAPI | `--output`, `--stdout`, `--force` |
| `--orca` | Добавляет аккаунт в Orca; текущий вход `agy` после этого тот же | — |
| `--agy` | Делает аккаунт текущим входом `agy` | `--force` |

- Без флага режима в терминале открывается меню. При перенаправлении потоков, а также с `--output` или `--stdout`, используется `--cpa`, поэтому токен из stdin целиком идёт на обмен.
- `--output` и `--stdout` нельзя указать вместе, и они есть только у `--cpa`.
- `--force` в режиме `--cpa` перезаписывает существующий файл. В режиме `--agy` он заменяет текущий вход без вопроса, резервная копия делается всегда.
- Путь `antigravity-oauth-token` в `--output` запрещён: для установки в `agy` есть `--agy`.

```bash
./dist/agy-cliproxyapi-by-refresh-token --cpa
./dist/agy-cliproxyapi-by-refresh-token --orca
./dist/agy-cliproxyapi-by-refresh-token --agy
```

Через аргумент:

```bash
./dist/agy-cliproxyapi-by-refresh-token --cpa \
  --refresh-token '1//...' \
  --output auth.json
```

Через stdin, без токена в списке аргументов процесса:

```bash
printf '%s' "$ANTIGRAVITY_REFRESH_TOKEN" | \
  ./dist/agy-cliproxyapi-by-refresh-token --cpa --output auth.json
```

Вывод JSON на stdout:

```bash
./dist/agy-cliproxyapi-by-refresh-token --cpa --stdout
```

### Установка прямо в Antigravity CLI (`--agy`)

```bash
./dist/agy-cliproxyapi-by-refresh-token --agy
```

Режим делает новый аккаунт текущим входом `agy` и работает только с хранилищем `agy`: Orca не вызывается и не изменяется.

- Хранилище выбирается так же, как его выбирает сам `agy`. В SSH-сессии, WSL, контейнере и на Linux без сессионной шины D-Bus это файл `~/.gemini/antigravity-cli/antigravity-oauth-token`. Иначе на macOS, Linux и Windows — системное хранилище ключей (Связка ключей, Secret Service, Диспетчер учётных данных), а если вход уже лежит в файле, то этот файл.
- Если вход уже есть, утилита предупреждает об этом. В терминале она спрашивает подтверждение до обращения к Google, в скриптах нужно явно указать `--force`.
- Заменённый вход сохраняется в `~/.gemini/antigravity-cli/antigravity-oauth-token.backup-<время>` с правами `0600`. Чтобы вернуть его на файловом хосте, скопируйте резервную копию обратно в `antigravity-oauth-token`. Копия содержит refresh token, поэтому удалите её, когда она станет не нужна.
- Если во время обмена токена вход в `agy` изменился (например, кто-то выполнил `agy login`), утилита ничего не заменяет и завершается с ошибкой.

### Добавление в Orca (`--orca`)

```bash
./dist/agy-cliproxyapi-by-refresh-token --orca
```

Orca должна быть запущена на этом компьютере. Запускайте утилиту в том же окружении, где работает Orca: на компьютере с настольной Orca — в локальном терминале, а не по SSH и не в WSL. На сервере Orca — на самом сервере.

Утилита делает то же, что кнопка **Settings → AI Provider Accounts → Antigravity → Save current account**, через тот же метод Orca (`accounts.antigravityAddCurrent`). Патч Orca не нужен.

1. До обращения к Google утилита проверяет, что Orca запущена и видит тот же вход `agy`, что и утилита. Если новый email уже сохранён в Orca, она ничего не меняет.
2. Текущий аккаунт `agy` сохраняется в Orca, чтобы его нельзя было потерять.
3. На несколько секунд `agy` переключается на новый аккаунт, и Orca сохраняет его.
4. Прежний аккаунт возвращается через саму Orca (`accounts.antigravitySelect`, как кнопка **Select**), поэтому Orca тоже показывает его текущим. Работающие сессии `agy` не трогаются. Если переключение через Orca не удалось, утилита записывает прежний вход в `agy` сама. Если до запуска `agy` был без входа, новый аккаунт остаётся текущим.

Если Orca не сохранила новый аккаунт, `agy` возвращается в состояние до запуска: к прежнему входу или без входа. Если вернуть его не получилось, утилита сообщит об этом: старый аккаунт уже сохранён в Orca, и его можно выбрать в настройках.

Агенты Antigravity, запущенные в эти несколько секунд, могут получить новый аккаунт. Поэтому перед переключением утилита проверяет, запущен ли `agy`, и, если да, выводит предупреждение с числом процессов. Работу она не останавливает. Лучше дождаться завершения агентов или не запускать новые, пока утилита работает. Если запущенный `agy` за это время сменит вход, утилита это заметит, остановится и ничего не потеряет. Если до запуска `agy` был без входа, переключения нет и проверка не нужна. На macOS при первом обращении к Связке ключей система может запросить доступ.

## Кроссплатформенная сборка

```bash
mkdir -p dist

CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 \
  go build -trimpath -ldflags="-s -w" -o dist/agy-cliproxyapi-darwin-arm64 .

CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -trimpath -ldflags="-s -w" -o dist/agy-cliproxyapi-linux-amd64 .

CGO_ENABLED=0 GOOS=windows GOARCH=amd64 \
  go build -trimpath -ldflags="-s -w" -o dist/agy-cliproxyapi-windows-amd64.exe .
```

Команда `make release` собирает macOS arm64/amd64, Linux arm64/amd64 и Windows amd64 в `dist/`.

## Тесты

```bash
go test ./...
```

Тесты используют локальный mock OAuth/Cloud Code server и не обращаются к Google.

## CI/CD и публикация релиза

GitHub Actions запускает тесты для изменений в `main` и pull request. После отправки нужной версии исходников в `main` создайте и отправьте тег:

```bash
git tag v0.1.0
git push origin v0.1.0
```

Тег `v*` запускает повторные тесты, сборку всех пяти платформ и публикацию GitHub Release. В релиз попадают архивы с бинарниками и файл `SHA256SUMS`; версия в именах архивов берётся из тега.

## Ошибки

`invalid_grant` означает, что Google отклонил refresh token для используемого OAuth client. Обычно требуется повторная OAuth-авторизация. В этом случае изменение JSON или повторный запуск не восстановят токен.

Ошибка получения `project_id` означает, что обмен токена уже прошёл, но Cloud Code не вернул проект через `loadCodeAssist` и `onboardUser`.

Credential JSON содержит секреты. Не публикуйте его и не добавляйте в Git.
