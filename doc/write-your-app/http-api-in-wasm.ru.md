# HTTP API в компоненте WebAssembly (экспериментально)

В этом руководстве создаётся приложение, которое хранит заметки в space Tarantool и предоставляет к ним доступ по HTTP:

| Запрос | |
| --- | --- |
| `PUT /notes/<id>` с `{"text": "..."}` | записать заметку |
| `GET /notes/<id>` | прочитать её |
| `GET /notes` | получить список заметок |
| `DELETE /notes/<id>` | удалить заметку |

HTTP-сервер и его маршрутизатор - компонент WebAssembly на Python. Он читает и записывает данные в space через box API SDK [tarantool-wasm](https://github.com/tarantool/tarantool-wasm-rs): `box.space['notes'].replace(...)`, `.get(...)`, `.delete(...)`. Lua-часть приложения создаёт space и запускает компонент.

Проект:

```text
notes/
├── app.manifest.toml
├── app/
│   └── init.lua                # модуль Lua: space и компонент
├── components/router/          # компонент, созданный командой tt wasm new
│   ├── main.py
│   └── wit/app.wit
└── .templates/default/
    └── config.yaml             # экземпляр
```

Нужен Tarantool 3.6 или новее на Linux (x86-64 или arm64) или macOS (arm64).
Для сборки используйте Docker и `jq` или
[установите локальные инструменты](../how-to/wasm-components.md#the-toolchains).

## Создание проекта {#create-the-project}

```console
$ mkdir notes && cd notes
$ git init
$ tt new
```

В `app.manifest.toml` задайте минимальную версию Tarantool:

```toml
[platform]
tarantool = ">=3.6.0"
```

Скачайте [`builder-images.json`](https://github.com/mandesero/tt-wasm/releases/download/v0.2.0/builder-images.json)
из релиза tt-wasm v0.2.0 в каталог `notes` и выберите образ Python по дайджесту.

```console
$ image=$(jq -er '.images[] | select(.target == "python") | .reference' builder-images.json)
$ tt wasm prepare --lang python --image "$image"
```

Если установили локальные утилиты, выполните
`tt wasm prepare --lang python --runner local`.

## Написание маршрутизатора {#write-the-router}

```console
$ tt wasm new router --lang python --template http
```

`new` создаёт маршрутизатор Python в `components/router/`, объявляет его
в манифесте и выводит Lua-модуль, который его запускает.

В файле `components/router/wit/app.wit` подключён API Tarantool из SDK
и экспортирован `wasi:cli/run`. Компонент работает до остановки.

```wit
package example:router@0.1.0;

world router {
  include tarantool:tarantool/guest@0.3.0;
  import docs:adder/ssl-bio@0.1.3;
  export wasi:cli/run@0.2.12;
}
```

`components/router/main.py` содержит весь сервер:

```python
import twr_python_sdk
twr_python_sdk.install(ports=['ssl', 'asyncio_dns'])

import http.server
import json
import re
import socket
import sys

from twr_python_sdk import tarantool as box
from wit.exports.wasi.cli_v0_2 import run


class Router:
    """Maps a method and a path pattern, /notes/<id:int>, to a handler."""

    def __init__(self):
        self.routes = []

    def route(self, method, pattern):
        def part(match):
            name, kind = match.group(1), match.group(2)
            return f'(?P<{name}>[0-9]+)' if kind == 'int' else f'(?P<{name}>[^/]+)'

        regex = re.compile('^' + re.sub(r'<(\w+)(?::(\w+))?>', part, pattern) + '$')

        def register(handler):
            self.routes.append((method, regex, pattern, handler))
            return handler

        return register

    def dispatch(self, method, path, body):
        known_path = False
        for route_method, regex, pattern, handler in self.routes:
            match = regex.match(path)
            if match is None:
                continue
            known_path = True
            if route_method == method:
                params = {
                    name: int(value) if f'<{name}:int>' in pattern else value
                    for name, value in match.groupdict().items()
                }
                return handler(body, **params)
        if known_path:
            return 405, {'error': f'{method} is not allowed on {path}'}
        return 404, {'error': f'no route for {path}'}


router = Router()


def note(row):
    return {'id': row[0], 'text': row[1]}


@router.route('GET', '/notes')
def list_notes(body):
    return 200, [note(row) for row in box.space['notes'].select(limit=100)]


@router.route('GET', '/notes/<id:int>')
def get_note(body, id):
    row = box.space['notes'].get(id)
    if row is None:
        return 404, {'error': f'no note {id}'}
    return 200, note(row)


@router.route('PUT', '/notes/<id:int>')
def put_note(body, id):
    text = json.loads(body)['text']
    return 200, note(box.space['notes'].replace((id, text)))


@router.route('DELETE', '/notes/<id:int>')
def delete_note(body, id):
    if box.space['notes'].delete(id) is None:
        return 404, {'error': f'no note {id}'}
    return 204, None


class Handler(http.server.BaseHTTPRequestHandler):
    """Parses one request with the standard library and answers with JSON."""

    def handle_one_request(self):
        self.close_connection = True
        super().handle_one_request()

    def serve(self):
        length = int(self.headers.get('Content-Length') or 0)
        body = self.rfile.read(length)
        try:
            status, payload = router.dispatch(self.command, self.path.split('?')[0], body)
        except (ValueError, KeyError, TypeError) as error:
            status, payload = 400, {'error': f'bad request: {error!r}'}
        data = b'' if payload is None else json.dumps(payload).encode()
        self.send_response(status)
        if data:
            self.send_header('Content-Type', 'application/json')
        self.send_header('Content-Length', str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    do_GET = do_POST = do_PUT = do_PATCH = do_DELETE = serve

    def log_message(self, format, *args):
        box.log.write(box.LogLevel.INFO, 'notes: ' + format % args)


@run.guest
class Run:
    """The server: wasm.run runs it on a thread of its own."""

    def run(self) -> None:
        host, port = sys.argv[0], int(sys.argv[1])
        with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as server:
            server.bind((host, port))
            server.listen()
            # A short accept timeout lets wasm.cancel stop the loop.
            server.settimeout(1)
            box.log.write(box.LogLevel.INFO, f'notes: listening on {host}:{port}')
            while True:
                try:
                    connection, address = server.accept()
                except TimeoutError:
                    continue
                with connection:
                    connection.settimeout(5)
                    try:
                        Handler(connection, address, server)
                    except Exception as error:
                        box.log.write(box.LogLevel.WARN, f'notes: {address}: {error!r}')
```

- `Run.run` - программа. Она слушает адрес, который Lua-модуль передаёт в аргументах, и последовательно отвечает на подключения. Таймаут `accept` даёт среде выполнения возможность остановить программу между подключениями.
- `Handler` разбирает запрос с помощью стандартной библиотеки `http.server`, передаёт маршрутизатору метод, путь и тело запроса и записывает ответ в формате JSON.
- `Router` сопоставляет метод и шаблон пути с обработчиком; если путь известен маршрутизатору, но метод другой, возвращается `405`, если путь неизвестен - `404`.
- Обработчики составляют REST API. `box.space['notes']` - space, созданный Lua-модулем; `replace`, `get`, `delete` и `select` выполняются в потоке транзакций Tarantool, как и одноимённые вызовы Lua.

## Написание Lua-модуля {#write-the-lua-module}

Сохраните Lua-модуль, который вывела команда `tt wasm new`, в `app/init.lua`:

```lua
local config = require('config')
local fiber = require('fiber')
local fio = require('fio')
local log = require('log')
local wasm = require('wasm')

box.schema.space.create('notes', {
    if_not_exists = true,
    format = {
        {name = 'id', type = 'unsigned'},
        {name = 'text', type = 'string'},
    },
})
box.space.notes:create_index('primary', {if_not_exists = true})

-- app.cfg.listen of config.yaml: where the HTTP API listens.
local listen = (config:get('app.cfg') or {}).listen or '127.0.0.1:8080'
local host, port = listen:match('^(.+):(%d+)$')

-- The router is a file of this package, next to this module.
local router = wasm.load(fio.pathjoin(debug.sourcedir(), 'dist/router.wasm'), {
    args = {host, port},
    inherit_env = false,
    -- The addresses the component may use. The check applies to the peers
    -- of the connections it accepts as well, so it names no ports: a client
    -- connects from a port of its own.
    allowed_ips = {host},
})

-- The router serves on a thread of its own; Tarantool stops it on shutdown.
local server = wasm.run(router)
log.info('notes: HTTP API on http://%s', listen)

fiber.create(function()
    local ok, err = pcall(wasm.join, server)
    log.info('notes: HTTP API stopped: %s', ok and 'done' or err)
end)

return {}
```

`wasm.load` загружает компонент с заданными возможностями: аргументами, без окружения экземпляра и с доступом к сети только по одному IP-адресу - тому, на котором он слушает. `wasm.run` запускает компонент в отдельном потоке и сразу возвращает управление; fiber записывает в журнал сообщение при его остановке. При завершении Tarantool останавливает компонент.

`debug.sourcedir()` возвращает каталог модуля: компонент - файл пакета рядом с ним, и в проекте, и в установленной версии.

## Объявление компонентов {#declare-the-components}

Добавьте Lua-модуль в `app.manifest.toml`:

```toml
[components.app]
path = "app"
```

Оба компонента находятся в пространстве имён пакета. Tarantool загружает
Lua-модуль через `require('notes')`. Бэкенд `wasm` помещает компонент рядом
с ним по пути `dist/router.wasm`.

## Описание экземпляра {#describe-the-instance}

`.templates/default/config.yaml`:

```yaml
app:
  module: notes
  cfg:
    listen: 127.0.0.1:8080

groups:
  group-001:
    replicasets:
      replicaset-001:
        instances:
          instance-001:
            iproto:
              listen:
              - uri: 127.0.0.1:3301
```

`app.module` загружает Lua-модуль; `app.cfg.listen` задаёт адрес HTTP API.

## Сборка и запуск {#build-and-run}

```console
$ tt wasm prepare
$ tt wasm fetch router
$ tt package build --locked
$ tt instance start
   • Starting an instance [notes:instance-001]...
```

Первый запуск занимает несколько секунд: среда выполнения компилирует компонент и сохраняет скомпилированную версию в `~/.cache/wasmtime`. Затем:

```console
$ curl -X PUT http://127.0.0.1:8080/notes/1 -d '{"text": "buy milk"}'
{"id": 1, "text": "buy milk"}
$ curl -X PUT http://127.0.0.1:8080/notes/2 -d '{"text": "call mom"}'
{"id": 2, "text": "call mom"}
$ curl http://127.0.0.1:8080/notes
[{"id": 1, "text": "buy milk"}, {"id": 2, "text": "call mom"}]
$ curl -X DELETE http://127.0.0.1:8080/notes/1
$ curl http://127.0.0.1:8080/notes/1
{"error": "no note 1"}
$ curl -X POST http://127.0.0.1:8080/notes/1
{"error": "POST is not allowed on /notes/1"}
```

Заметки хранятся в записях space, что видно в консоли экземпляра:

```console
$ echo "return box.space.notes:select()" | tt connect notes:instance-001 -f-
---
- - [2, 'call mom']
...
$ tt instance logs notes:instance-001 | grep 'I> notes:'
notes:instance-001: ... I> notes: HTTP API on http://127.0.0.1:8080
notes:instance-001: ... I> notes: listening on 127.0.0.1:8080
notes:instance-001: ... I> notes: "PUT /notes/1 HTTP/1.1" 200 -
...
$ tt instance stop --yes
```

Компонент пишет в журнал экземпляра через `box.log`. После изменения компонента выполните `tt package build --locked` и перезапустите экземпляр.

## Примечания {#notes}

- Сервер обрабатывает по одному подключению за раз в потоке компонента: если клиент ничего не отправляет, остальные ждут 5 секунд - таймаут подключения.
- Доступ компонента к сети проверяется и для принимаемых подключений: `allowed_ips` должен включать адреса клиентов, а `allowed_ports` запретил бы всех клиентов, поскольку каждый подключается со своего порта. Сервер можно запустить на `127.0.0.1` и поставить перед ним proxy либо указать адреса клиентов.
- Сохраните манифест и локфайлы в Git. Файлы `.gitignore` проекта исключают
  `wasm.local.json`, результаты сборки и сгенерированные зависимости.
  После checkout подготовьте инструменты и выполните `tt wasm fetch router`
  перед сборкой. Состояние подготовки и привязок показывает `tt wasm status`.
- Rock-сервер раздаёт rock `wasm` всем машинам, поэтому пакет устанавливается в другом месте и упакованный вместе с зависимостями, как описано в руководстве [Первый пакет](../get-started/first-package.md#pack), и без них. Локальная сборка модуля (`tt wasm prepare --from`) упаковывается только для этой машины; см. [Запуск компонентов WebAssembly](../how-to/wasm-components.md#share-the-rock).
