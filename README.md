# agy-cliproxyapi-by-refresh-token

Небольшая автономная утилита на Go, которая обменивает Antigravity Google refresh token на готовый OAuth credential JSON для CLIProxyAPI.

Утилита:

- обменивает refresh token на access token;
- получает email через Google UserInfo;
- определяет `project_id` через `loadCodeAssist`, при необходимости выполняет `onboardUser`;
- сохраняет `access_token`, `refresh_token`, `expires_in`, `timestamp`, `expired`, `email` и `project_id`;
- создаёт файл с правами `0600` и не перезаписывает его без `--force`;
- использует только стандартную библиотеку Go, без внешних зависимостей.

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

Через переменную окружения:

```bash
export ANTIGRAVITY_REFRESH_TOKEN='1//...'
./dist/agy-cliproxyapi-by-refresh-token
```

По умолчанию будет создан `antigravity-<email>.json`. Его нужно поместить в `auth-dir` CLIProxyAPI.

Через аргумент:

```bash
./dist/agy-cliproxyapi-by-refresh-token \
  --refresh-token '1//...' \
  --output auth.json
```

Через stdin, без токена в списке аргументов процесса:

```bash
printf '%s' "$ANTIGRAVITY_REFRESH_TOKEN" | \
  ./dist/agy-cliproxyapi-by-refresh-token --output auth.json
```

Вывод JSON на stdout:

```bash
./dist/agy-cliproxyapi-by-refresh-token --stdout
```

Перезапись существующего файла:

```bash
./dist/agy-cliproxyapi-by-refresh-token --force
```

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
