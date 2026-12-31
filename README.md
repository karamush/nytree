# newyear-tree 🎄

Анимированная новогодняя ёлка в терминале на Go + [Bubble Tea](https://github.com/charmbracelet/bubbletea):
гирлянда, мерцающие игрушки, звезда, снег и обратный отсчёт до Нового года.
Пока ёлка запущена, экран не засыпает.

## Сборка и запуск

```bash
go build -o newyear-tree .
./newyear-tree
```

Или через make:

```bash
make run
```

## Управление

| Клавиша | Действие |
|---|---|
| `q`, `Esc`, `Ctrl+C` | выход |
| `Пробел` | пауза / продолжить |
| `s` | включить / выключить снег |

## Флаги

| Флаг | По умолчанию | Описание |
|---|---|---|
| `-text` | `С Новым годом!` | текст под ёлкой |
| `-speed` | `100ms` | интервал кадра (минимум `10ms`) |
| `-snow` | `80` | число частиц снега (`0` — выключить) |
| `-lights` | `true` | гирлянда |
| `-ornaments` | `true` | игрушки |
| `-ornament-chars` | `o@*` | символы игрушек |
| `-star` | `true` | звезда на макушке |
| `-height` | `12` | высота ёлки в строках (минимум `3`); если не влезает в терминал — уменьшается автоматически |
| `-countdown` | `false` | показывать обратный отсчёт до Нового года вместо текста |
| `-no-sleep-lock` | `false` | не блокировать засыпание экрана |

Примеры:

```bash
./newyear-tree -text "Счастья в новом году!" -height 16 -speed 70ms
./newyear-tree -countdown -snow 150 -ornament-chars "★●◆"
./newyear-tree -no-sleep-lock -lights=false -ornaments=false
```

## Блокировка засыпания экрана

По умолчанию приложение запускает дочерний процесс

```
systemd-inhibit --what=idle:sleep --mode=block ... tail --pid=<наш pid> -f /dev/null
```

который держит блокировку `idle` и `sleep`, пока жив процесс ёлки, и снимает её при выходе
(в том числе если процесс завершили аварийно — `tail --pid` завершится сам).
Если `systemd-inhibit` недоступен, используется X11-фолбэк через `xset s off` / `xset -dpms`
(с восстановлением при выходе). На Wayland без systemd-logind блокировка может не сработать —
отключить её можно флагом `-no-sleep-lock`.

## Структура

```
main.go                 разбор флагов, запуск Bubble Tea, блокировка сна
internal/config         настройки и валидация флагов
internal/canvas         буфер ячеек и рендер ANSI
internal/tree           генерация ёлки, гирлянды, игрушек
internal/snow           слои снежинок с ветром
internal/sleeplock      systemd-inhibit / xset
internal/ui             модель Bubble Tea и отрисовка кадра
```

## Тесты

```bash
go test ./...
```
