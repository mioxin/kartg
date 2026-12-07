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

- `admin` — административная учетная запись. При первом создании пароль задается через `ADMIN_PASSWORD`; переменная используется только для начальной настройки и не перезаписывает пароль при перезапуске.
- `user` — legacy-учетная запись, создаваемая без пароля; пустой пароль не принимается при входе. Новые учетные записи создает администратор в разделе **Пользователи**.

В production `ADMIN_PASSWORD` и `JWT_SECRET` длиной не менее 32 символов должны быть заданы при каждом запуске. `ADMIN_PASSWORD` создаёт пароль нового администратора или однократно заполняет пустой пароль существующей записи; пароль с уже заполненным хешем при обновлениях не перезаписывается.

### Управление пользователями

Администратор открывает раздел **Пользователи** и может:

- Создать обычную учетную запись. KartG генерирует случайный временный пароль и показывает его администратору только в ответе на создание. Передайте пароль пользователю безопасным способом.
- Создать учетную запись аналитика. Аналитик может просматривать картриджи, историю и отчеты, но не может регистрировать картриджи, отправлять их на заправку, принимать с заправки или списывать. Кнопки этих действий отключены; сервер также запрещает такие запросы.
- При первом входе пользователь обязан задать постоянный пароль. До этого доступны проверка текущей учётной записи и выход; остальные API требуют сменить временный пароль. Это ограничение действует и при обращении к API напрямую.
- Заблокировать или разблокировать вход. Блокировка запрещает новые входы и немедленно отзывает доступ по уже выданным токенам. При разблокировке прежние токены не восстанавливаются.
- Удалить учетную запись. Удаление мягкое: пользователь больше не отображается и не может войти, а запись остается в базе для сохранения истории. Имя удаленной учетной записи остается зарезервированным.

Администратор не может заблокировать или удалить собственную учетную запись. Администраторские учетные записи защищены от блокировки и удаления через этот раздел. Смена пароля требует текущий пароль и отзывает прежние сессии; после смены сервер выдает новую сессию. Временный пароль нельзя сохранить как постоянный. При неверном текущем пароле интерфейс показывает ошибку, а пароль не меняется.

Для первого входа используйте `admin` с паролем из `ADMIN_PASSWORD`; затем создайте обычную учетную запись через раздел **Пользователи**. Начальная запись `user` без пароля оставлена для совместимости и не может войти в систему.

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

Workflow публикует образ и снимок Helm chart с digest в ветку `deploy/kartg`. Оператор задаёт адрес образа, хранилище, секреты и входящий трафик в конфигурации своего окружения. Для автодеплоя Flux читает эту ветку через локальные `GitRepository` и `HelmRelease`. GitHub Actions не требует kubeconfig.

Для ручной установки создайте namespace и Secret с `JWT_SECRET` и `ADMIN_PASSWORD`. Скопируйте нейтральный пример [`values.local.yaml`](values.local.yaml) в `values.override.yaml`. Этот локальный файл исключён из Git.

- `image.repository` и `image.tag` или `image.digest` задают образ.
- `secret.existingSecret` указывает имя существующего Secret в namespace релиза. Значения секретов храните отдельно.
- `persistence.existingClaim` подключает существующий PVC. Для нового PVC задайте размер и при необходимости StorageClass.
- `ingress.enabled` включайте для внешнего доступа. Укажите свой хост, класс Ingress и при необходимости TLS Secret.

```bash
helm lint ./charts/kartg -f values.override.yaml
helm upgrade --install kartg ./charts/kartg --namespace kartg -f values.override.yaml
```

Примеры локальных настроек и Flux приведены в [документации Helm chart](charts/kartg/README.md).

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
| `ADMIN_PASSWORD` | пусто | Начальный пароль `admin`, применяется только при создании учетной записи |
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
