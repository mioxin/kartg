# kartg 🖨️

Система учета жизненного цикла картриджей для лазерных принтеров.

Проект объединяет бэкенд на Go, gRPC-слой и React-фронтенд в одном приложении. Основные сценарии: регистрация картриджей, выдача на заправку, прием после заправки, утилизация, аналитика по заправкам и экспорт статистики за выбранный период.

---

## Основные возможности

- Полный жизненный цикл картриджа: регистрация, отправка на заправку, прием, утилизация.
- Автоматический подсчет общего количества заправок для каждого картриджа.
- Глобальная статистика по состояниям картриджей.
- Аналитика по утилизированным картриджам: отдельный столбчатый график на каждый тип картриджа.
- Экспорт статистики в CSV и TXT за выбранный период.
- Если данных за период нет, экспорт явно содержит сообщение: "за период <дата> - <дата> данных нет".
- Период по умолчанию выставляется от самой ранней до самой поздней даты среди доступных данных.
- JWT-аутентификация, защитные маршруты и базовые роли пользователей.
- SQLite в WAL-режиме с хранением в едином файле базы.

---

## Технологический стек

### Бэкенд
- Go
- gRPC + gRPC-Gateway
- SQLite + GORM
- slog, bcrypt, JWT

### Фронтенд
- React + TypeScript + Vite
- Zustand
- Tailwind CSS

### Инфраструктура
- Docker Compose
- Kubernetes и Helm
- Flux CD для production GitOps-деплоя
- GitHub Actions для тестирования, сборки и продвижения образа
- Makefile для сборки, запуска и локальных проверок

---

## 🏗 Архитектура данных

### Основные сущности

#### `Cartridge` (Картридж)
| Поле | Тип | Описание |
| :--- | :--- | :--- |
| `ID` | String | Уникальный идентификатор (серийный номер/штрихкод) |
| `Model` | String | Модель принтера/картриджа |
| `Status` | Enum | `InUse`, `Refilling`, `Retired` |
| `TotalRefills` | Int | Счетчик успешных заправок |
| `CreatedAt` | Time | Дата первой регистрации |
| `RetiredAt` | Time | Дата списания (если утилизирован) |

#### `Transaction` (Операция)
| Поле | Тип | Описание |
| :--- | :--- | :--- |
| `ID` | UUID | ID транзакции |
| `CartridgeID` | String | Ссылка на картридж |
| `Type` | Enum | `SendToRefill`, `ReceiveFromRefill`, `Retirement`, `Registration` |
| `Timestamp` | Time | Время операции |
| `Comment` | String | Комментарий оператора |

---

## 🔐 Авторизация

При первом запуске приложение создает пользователей:

- `admin` — административная учетная запись. Пароль задается через `ADMIN_PASSWORD`.
- `user` — legacy-учетная запись, создаваемая без пароля. Пустой пароль не принимается при входе; для работы администратор должен создать отдельного пользователя с паролем.

Для первого входа в production обязательно задайте `ADMIN_PASSWORD` и `JWT_SECRET` длиной не менее 32 символов. Регистрация новых пользователей доступна только аутентифицированному администратору; роль `admin` нельзя назначить через публичный API.

### JWT токены

- Время жизни: 24 часа
- Хранение: `localStorage`
- Алгоритм: HS256
- Секрет обязателен и не имеет production fallback

Секреты передавайте через переменные окружения, Kubernetes Secret или внешний secret manager. Не добавляйте реальные секреты в Git или Helm values.

---

## 🌐 Многоязычность (i18n)

### Поддерживаемые языки
- 🇷🇺 **Русский** (ru) — язык по умолчанию
- 🇬🇧 **English** (en)

### Определение языка
1. Query параметр: `?lang=en` или `?lang=ru`
2. Заголовок `Accept-Language`
3. Язык по умолчанию: русский

### Примеры запросов
```bash
# English
curl http://localhost:8080/api/v1/health?lang=en

# Русский (по умолчанию)
curl http://localhost:8080/api/v1/health
```

### Добавление нового языка
1. Создайте файл `internal/i18n/locales/{code}.json`
2. Добавьте переводы
3. Обновите `internal/i18n/i18n.go`

---

## 🚀 Быстрый старт

### Требования

- Docker и Docker Compose для контейнерного запуска
- Go 1.26+ и Node.js 22+ для локальной разработки
- Helm 3 для Kubernetes-развертывания

### Локальный запуск через Makefile

`make start` собирает backend и frontend перед запуском, сохраняет локальный backend-процесс и запускает Vite на порту `3000`:

```bash
export JWT_SECRET="$(openssl rand -base64 32)"
export ADMIN_PASSWORD="replace-with-a-local-password"
make start
```

Остановить сервер:

```bash
make stop
```

Веб-интерфейс: `http://localhost:3000`

HTTP gateway и встроенный production frontend: `http://localhost:8080`

### Docker Compose

Секреты задаются не в образе и не в compose-файле:

```bash
export JWT_SECRET="$(openssl rand -base64 32)"
export ADMIN_PASSWORD="replace-with-a-local-password"
docker compose up -d --build
```

Production-образ доступен на `http://localhost:8080`. Данные SQLite хранятся в named volume `kartg-data`.

Для отдельного Vite-сервера разработки:

```bash
docker compose --profile dev up --build
```

### Kubernetes через Helm

Chart запускает ровно одну replica с RWO PVC для SQLite и использует один pod для HTTP gateway и статического frontend.

Для production деплой автоматизирован через GitHub Actions и Flux CD. При push в `main` workflow проверяет код, собирает и публикует Docker-образ с immutable digest, затем обновляет ветку `deploy/kartg` chart-ом и digest. Flux отслеживает эту ветку и применяет HelmRelease в кластере. GitHub Actions не хранит kubeconfig и не подключается напрямую к кластеру.

Production overlay из `deploy/production/values.yaml` включает Ingress через Traefik для `kartg.mioxin.xyz` и использует существующий PVC `kartg-data`. Перед включением reconciliation в кластере должны быть настроены Flux `GitRepository` с именем `kartg-production`, отслеживающий ветку `deploy/kartg`, и Secret `kartg-secrets` с `JWT_SECRET` и `ADMIN_PASSWORD`. PVC `kartg-data` также должен быть создан заранее. `HelmRelease` ожидает Flux source с указанным именем и ServiceAccount `kartg-helm` с необходимыми RBAC-разрешениями.

Проверить production chart локально можно командами:

```bash
helm lint ./charts/kartg \
  --set secret.existingSecret=kartg-secrets \
  --set image.repository=ghcr.io/your-org/kartg \
  --set image.digest=sha256:replace-me
```

Ручная установка chart без Flux остаётся доступной:

```bash
kubectl create namespace kartg
kubectl -n kartg create secret generic kartg-secrets \
  --from-literal=JWT_SECRET="$(openssl rand -base64 32)" \
  --from-literal=ADMIN_PASSWORD="replace-with-a-production-password"

helm upgrade --install kartg ./charts/kartg \
  --namespace kartg \
  --set secret.existingSecret=kartg-secrets \
  --set image.repository=ghcr.io/your-org/kartg \
  --set image.digest=sha256:replace-me
```

Не передавайте production secret через `--set secret.jwtSecret`. Для собственного окружения настройте `ingress.host`, TLS и ingress class в values-файле.

---

## Состояния картриджей

- `InUse` — в использовании
- `Refilling` — на заправке
- `Retired` — утилизирован

---

## 📖 API Документация

Проект использует gRPC-Gateway. Основные REST-маршруты находятся под префиксом `/api/v1`, а экспорт доступен через `/api/v1/export/...`.

Для проверки доступности сервиса используйте:

- `/health` — legacy health response
- `/livez` — liveness
- `/readyz` — readiness с проверкой SQLite

Во встроенном Docker/Helm-запуске frontend раздается gateway на том же порту `8080`; отдельный Swagger route не публикуется.

### Основные группы методов

- `CartridgeService`: управление реестром картриджей
- `OperationService`: выполнение операций
- `AnalyticsService`: получение статистики
- `Export`: выгрузка отчетов

---

## ⚙️ Конфигурация

Настройка осуществляется переменными окружения или CLI-флагами.

| Переменная | Значение по умолчанию | Описание |
| :--- | :--- | :--- |
| `DB_PATH` | `data/kartg.db` | Путь к SQLite; в контейнере `/app/data/kartg.db` |
| `HTTP_PORT` | `8080` | Порт HTTP/gRPC-Gateway |
| `GRPC_PORT` | `50051` | Внутренний порт gRPC |
| `WEB_ROOT` | `web` локально | Путь к собранному frontend |
| `LOG_LEVEL` | `info` | Уровень логирования |
| `KARTG_ENV` | не задан | В production установить `production` |
| `JWT_SECRET` | обязателен | JWT-секрет, минимум 32 символа |
| `ADMIN_PASSWORD` | пусто | Пароль пользователя `admin` |
| `CUSTOMER` | `DEFAULT CUSTOMER` | Заказчик в печатном акте |
| `SUPPLIER` | `DEFAULT SUPPLIER` | Поставщик в печатном акте |

---

## Структура проекта

```text
kartg/
├── .github/
│   ├── workflows/
│   └── proto-gen/
├── api/
│   └── proto/
├── charts/
│   └── kartg/
├── deploy/
│   └── production/
├── cmd/
│   └── server/
├── data/
├── internal/
│   ├── database/
│   ├── gateway/
│   ├── i18n/
│   ├── models/
│   └── service/
├── scripts/
├── third_party/
├── web/
├── docker-compose.yml
├── Dockerfile
├── Makefile
├── go.mod
├── README.md
```

---

## Тестирование

```bash
# Все Go-тесты
go test ./...

# Тесты с покрытием
go test ./... -coverprofile=coverage.out
go tool cover -func=coverage.out
go tool cover -html=coverage.out -o coverage.html

# Конкретный пакет
go test ./internal/service/... -v

# Полный локальный gate: unit, race, lint и diff check
make check

# Frontend: проверки и сборка
cd web
npm ci
npm run lint:ci
npx tsc --noEmit
npm run build

# Helm: lint после установки Helm 3
helm lint ./charts/kartg \
  --set secret.existingSecret=kartg-secrets \
  --set image.repository=ghcr.io/your-org/kartg \
  --set image.digest=sha256:replace-me
```

### Типы тестов
- **Unit-тесты**: Сервисы (Cartridge, Operation, Analytics, Auth)
- **Модельные тесты**: Валидация переходов статусов
- **E2E тесты**: Полный цикл жизни картриджа (Регистрация → 5 циклов заправки → Утилизация)

---

## 📊 Функционал отчетности

Система позволяет выгружать данные без визуализации на клиенте. Бэкенд формирует файл потоково и отдает его браузеру.

1.  **Отчет за период:** Количество заправок за выбранные даты.
2.  **История картриджа:** Полная хронология жизни конкретного ID.
3.  **Ресурс картриджа:** Статистика по утилизированным картриджам (сколько заправок прожили).
4. Анализ количества заправок до утилизации по типам картриджа в виде графика

**Форматы экспорта:**
*   `.csv` (совместим с Excel, Google Sheets)
*   `.txt` (табулированный текст)

---

## 🤝 Разработка

### Локальный запуск (без Docker)

```bash
export JWT_SECRET="$(openssl rand -base64 32)"
export ADMIN_PASSWORD="replace-with-a-local-password"
make start
```

Для ручного запуска без Makefile:

```bash
make build
JWT_SECRET="$JWT_SECRET" ADMIN_PASSWORD="$ADMIN_PASSWORD" ./kartg-server

cd web
npm ci
npm run dev
```

Backend использует `.env` из корня проекта, если файл присутствует. Vite читает тот же корневой `.env` и проксирует `/api` на `HTTP_PORT`, по умолчанию `8080`.

### Генерация protobuf файлов

Если вы изменяете `.proto` файлы, сгенерируйте Go код:

```bash
make install-tools  # Установка protoc плагинов (один раз)
make gen            # Генерация Go кода из api/proto/service.proto
```

### Тестирование
```bash
go test ./...
```

## CI/CD и production deployment

Workflow `.github/workflows/ci-cd.yml` запускается для pull request и push в `main`/`master`. Он выполняет Go tests и lint, frontend lint/typecheck/build, собирает Docker-образ и проверяет Helm chart. При push в `main` образ публикуется в GHCR с тегом commit SHA и digest; deploy job обновляет production chart и digest в ветке `deploy/kartg`.

Flux CD отслеживает эту deployment-ветку и reconciles `HelmRelease`. Для этой схемы кластерные credentials не передаются GitHub Actions. Успешная публикация образа означает, что workflow отправил deployment revision; фактическое состояние приложения проверяется в Flux/Kubernetes.

---

## Лицензия

MIT
