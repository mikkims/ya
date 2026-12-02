# go-musthave-shortener-tpl

Шаблон репозитория для трека «Сервис сокращения URL».

## Начало работы

1. Склонируйте репозиторий в любую подходящую директорию на вашем компьютере.
2. В корне репозитория выполните команду `go mod init <name>` (где `<name>` — адрес вашего репозитория на GitHub без префикса `https://`) для создания модуля.

## Обновление шаблона

Чтобы иметь возможность получать обновления автотестов и других частей шаблона, выполните команду:

```
git remote add -m v2 template https://github.com/Yandex-Practicum/go-musthave-shortener-tpl.git
```

Для обновления кода автотестов выполните команду:

```
git fetch template && git checkout template/v2 .github
```

Затем добавьте полученные изменения в свой репозиторий.

## Запуск автотестов

Для успешного запуска автотестов называйте ветки `iter<number>`, где `<number>` — порядковый номер инкремента. Например, в ветке с названием `iter4` запустятся автотесты для инкрементов с первого по четвёртый.

При мёрже ветки с инкрементом в основную ветку `main` будут запускаться все автотесты.

Подробнее про локальный и автоматический запуск читайте в [README автотестов](https://github.com/Yandex-Practicum/go-autotests).

## Структура проекта

Приведённая в этом репозитории структура проекта является рекомендуемой, но не обязательной.

Это лишь пример организации кода, который поможет вам в реализации сервиса.

При необходимости можно вносить изменения в структуру проекта, использовать любые библиотеки и предпочитаемые структурные паттерны организации кода приложения, например:
- **DDD** (Domain-Driven Design)
- **Clean Architecture**
- **Hexagonal Architecture**
- **Layered Architecture**

### Аудит

Параметры `--audit-file` и `--audit-url` независимо включают запись событий в файл и отправку HTTP POST. Непустые `AUDIT_FILE` и `AUDIT_URL` имеют приоритет над флагами. Без настроек аудит отключён. HTTP-адрес должен быть абсолютным URL с HTTP или HTTPS.

При успешном сокращении и переходе формируются события `shorten` и `follow` с полями `ts` (Unix-секунды), `action`, `user_id`, `url` (исходный URL). Файл дополняется записями JSON Lines; новый файл создаётся с правами 0600. HTTP-приёмнику отправляется JSON с тайм-аутом три секунды, перенаправления отключены. Доставка асинхронная, с ограниченными очередями и повторами временных HTTP-ошибок; ошибка приёмника не меняет ответ клиенту. Условия потерь и завершения описаны ниже. Аудит содержит идентификаторы пользователей и исходные URL, поэтому доступ к приёмникам следует ограничить.

## Бенчмарки и профиль памяти

Измерения выполнены на macOS arm64, Apple M1 Max, Go 1.26.6, `GOMAXPROCS=2`. Данные синтетические: 1000 URL в Memory, по 100 на каждого из десяти пользователей. HTTP-бенчмарк использует реальный router, аутентификацию и gzip через `httptest` без сетевого listener; результаты не отражают PostgreSQL и сеть. Запись использует ограниченные партии; создание fixture выполняется вне измеряемого времени.

```sh
GOMAXPROCS=2 GIN_MODE=release go test ./internal/{storage,service,handler,gzip} -run '^$' -bench . -benchmem -count=5 -benchtime=100x
GOMAXPROCS=2 go test ./internal/handler -run '^$' -bench '^BenchmarkRouterUserURLsGzip$' -benchtime=1000x -count=1 -memprofile=profiles/result.pprof -memprofilerate=1 -o /tmp/shortener-handler.test
go tool pprof -top -sample_index=alloc_space profiles/base.pprof
go tool pprof -list='compress/flate.NewWriter' -sample_index=alloc_space profiles/base.pprof
go tool pprof -peek='compress/flate.NewWriter' -sample_index=alloc_space profiles/base.pprof
go tool pprof -http=localhost:8081 profiles/base.pprof
go tool pprof -top -sample_index=alloc_space -diff_base=profiles/base.pprof profiles/result.pprof
go tool pprof -top -sample_index=alloc_objects -diff_base=profiles/base.pprof profiles/result.pprof
go tool pprof -top -sample_index=inuse_space -diff_base=profiles/base.pprof profiles/result.pprof
go tool pprof -top -sample_index=inuse_objects -diff_base=profiles/base.pprof profiles/result.pprof
```

Для исходного профиля использовалась та же команда с `profiles/base.pprof` до изменения gzip. Оба профиля получены с одинаковой версией Go, fixture и параметрами, включая 1000 операций и `-memprofilerate=1`. В исходном `alloc_space` совокупная доля `compress/flate.NewWriter` составила 89,75%. Разница `alloc_space` для этого пути составила −771329,84 КБ совокупно; повторное использование `gzip.Writer` уменьшает расходы на создание компрессора.

Пять отдельных запусков целевого бенчмарка до изменения: 208518–349502 ns/op, 892434–896998 B/op, 806–808 allocs/op; после: 139868–260358 ns/op, 92298–108937 B/op, 787 allocs/op. Разброс времени зависит от нагрузки на машину и не является гарантией. Профиль `alloc_objects` также показывает отрицательную разницу; `inuse_space` в этом снимке вырос примерно на 829 КБ, `inuse_objects` изменился примерно на один объект. Пул может удерживать компрессоры до сборки мусора: уменьшение выделений не доказывает уменьшение удерживаемого heap.

Визуализация pprof требует Graphviz: при измерении `dot` отсутствовал, поэтому визуальный результат не получен. Команды `top`, `list`, `peek` и текстовые сравнения выполнены; сырые результаты и ограничения проверок хранятся в evidence задачи DevFlow.

Фактический вывод сравнения профилей по суммарным выделенным байтам:

```text
File: handler.test
Type: alloc_space
Time: 2026-11-27 15:03:21 MSK
Showing nodes accounting for -781490.09kB, 88.76% of 880464.18kB total
Dropped 107 nodes (cum <= 4402.32kB)
      flat  flat%   sum%        cum   cum%
 -634392kB 72.05% 72.05% -771329.84kB 87.60%  compress/flate.NewWriter (inline)
-133144.22kB 15.12% 87.17% -133144.22kB 15.12%  compress/flate.(*compressor).initDeflate (inline)
-7331.25kB  0.83% 88.01% -7331.25kB  0.83%  bytes.growSlice
-6608.25kB  0.75% 88.76% -6608.25kB  0.75%  compress/flate.(*huffmanEncoder).generate
  -14.38kB 0.0016% 88.76% -7345.62kB  0.83%  bytes.(*Buffer).grow
   -0.05kB 5.3e-06% 88.76% -778966.62kB 88.47%  github.com/gin-gonic/gin.(*Context).Render
    0.05kB 5.3e-06% 88.76% -778981.25kB 88.47%  github.com/mikkims/ya/internal/handler.(*handler).getUserURLs
         0     0% 88.76% -4994.50kB  0.57%  bytes.(*Buffer).WriteString
         0     0% 88.76% -6608.25kB  0.75%  compress/flate.(*Writer).Close (inline)
         0     0% 88.76% -6608.25kB  0.75%  compress/flate.(*compressor).close
         0     0% 88.76% -6608.25kB  0.75%  compress/flate.(*compressor).deflate
         0     0% 88.76% -136937.84kB 15.55%  compress/flate.(*compressor).init
         0     0% 88.76% -6608.25kB  0.75%  compress/flate.(*compressor).writeBlock
         0     0% 88.76% -4405.50kB   0.5%  compress/flate.(*huffmanBitWriter).indexTokens
         0     0% 88.76% -6608.25kB  0.75%  compress/flate.(*huffmanBitWriter).writeBlock
         0     0% 88.76% -6608.25kB  0.75%  compress/gzip.(*Writer).Close
         0     0% 88.76% -771329.84kB 87.60%  compress/gzip.(*Writer).Write
         0     0% 88.76% -7364.88kB  0.84%  encoding/json.(*encodeState).marshal
         0     0% 88.76% -7364.88kB  0.84%  encoding/json.(*encodeState).reflectValue
         0     0% 88.76% -7497.17kB  0.85%  encoding/json.Marshal
         0     0% 88.76% -7364.41kB  0.84%  encoding/json.arrayEncoder.encode
         0     0% 88.76% -7364.41kB  0.84%  encoding/json.sliceEncoder.encode
         0     0% 88.76% -7350.03kB  0.83%  encoding/json.structEncoder.encode
         0     0% 88.76% -778966.62kB 88.47%  github.com/gin-gonic/gin.(*Context).JSON (inline)
         0     0% 88.76% -778982.09kB 88.47%  github.com/gin-gonic/gin.(*Context).Next
         0     0% 88.76% -779114.28kB 88.49%  github.com/gin-gonic/gin.(*Engine).ServeHTTP
         0     0% 88.76% -778982.09kB 88.47%  github.com/gin-gonic/gin.(*Engine).handleHTTPRequest
         0     0% 88.76% -771469.56kB 87.62%  github.com/gin-gonic/gin.(*responseWriter).Write
         0     0% 88.76% -7497.02kB  0.85%  github.com/gin-gonic/gin/codec/json.jsonApi.Marshal
         0     0% 88.76% -778966.58kB 88.47%  github.com/gin-gonic/gin/render.JSON.Render
         0     0% 88.76% -778966.58kB 88.47%  github.com/gin-gonic/gin/render.WriteJSON
         0     0% 88.76% -771469.56kB 87.62%  github.com/mikkims/ya/internal/gzip.(*responseWriter).Write
         0     0% 88.76% -6607.98kB  0.75%  github.com/mikkims/ya/internal/gzip.(*responseWriter).finish
         0     0% 88.76% -778982.09kB 88.47%  github.com/mikkims/ya/internal/handler.(*handler).authenticate
         0     0% 88.76% -785722.42kB 89.24%  github.com/mikkims/ya/internal/handler.BenchmarkRouterUserURLsGzip
         0     0% 88.76% -785722.27kB 89.24%  github.com/mikkims/ya/internal/handler.benchmarkRouter.benchmarkRouter.MiddlewareGzip.func1.func2
         0     0% 88.76% -785722.27kB 89.24%  net/http.HandlerFunc.ServeHTTP
         0     0% 88.76% -784927.36kB 89.15%  testing.(*B).launch
         0     0% 88.76% -785722.25kB 89.24%  testing.(*B).runN
```

## Документация Go

Документацию пакета можно посмотреть командой `go doc -all ./internal/handler`.
Исполняемые примеры HTTP API запускаются командой `go test -run '^Example' ./internal/handler`.

## Ключ JWT и аудит

Переменная `JWT_SECRET` задаёт ключ подписи cookie и должна содержать не менее 32 байт. При пустом значении сервер создаёт случайный временный ключ при каждом запуске и выводит предупреждение; после перезапуска прежние cookie недействительны. Смена ключа также делает прежние cookie недействительными.

Для каждого настроенного получателя аудита используется отдельная очередь на 100 событий и один обработчик. Запросы не ожидают доставки; при переполнении очереди события теряются, их число выводится в журнале. При аварийной остановке события также могут потеряться. HTTP-получатель повторяет временные ошибки до двух раз с задержками 100 и 200 мс, ограничением одной секунды на попытку и общим бюджетом три секунды; повторы могут привести к дублированию POST. Перенаправления и обычные ответы 4xx не повторяются. При штатной остановке сервер сначала ожидает HTTP-обработчики. Если они не завершились за десять секунд, сервер закрывает соединения и отменяет контексты запросов, затем дожидается выхода обработчиков. После этого он до пяти секунд освобождает очереди аудита и закрывает файл. Обработчик, игнорирующий отмену контекста, может задержать остановку.
