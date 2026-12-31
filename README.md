# newyear-tree 🎄

Анимированная новогодняя ёлка в терминале на Go + [Bubble Tea](https://github.com/charmbracelet/bubbletea):
гирлянда, мерцающие игрушки, звезда, снег, салюты в Новый год и обратный отсчёт.
Пока ёлка запущена, экран не засыпает.

## Как это выглядит

[![Демонстрация работы](./.github/readme_assets/demo.gif)](./.github/readme_assets/demo.webm)

![Ёлка в терминале](.github/readme_assets/screenshot.webp)

![Ёлка на экране CRT-монитора](.github/readme_assets/screenshot-crt.webp)

## Установка и запуск

Готовые бинарники для Linux, macOS, Windows и OpenBSD публикуются в
[GitHub Releases](https://github.com/karamush/nytree/releases) — их собирает
GoReleaser по тегу `v*`.

Сборка из исходников:

```bash
go build -o newyear-tree .
./newyear-tree
```

Или через make:

```bash
make run
```

Локальная проверка релизной сборки (нужен [goreleaser](https://goreleaser.com)):

```bash
goreleaser release --clean --snapshot
```

Ёлка и снег подстраиваются под размер терминала на лету (в том числе при изменении
размера окна): ёлка по умолчанию занимает всю доступную высоту, снег распределяется
по всей ширине и меняет плотность пропорционально площади экрана.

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
| `-snow` | `64` | плотность снега (частиц на экран 80×24; число частиц пересчитывается под размер окна, `0` — выключить) |
| `-lights` | `true` | гирлянда |
| `-ornaments` | `true` | игрушки |
| `-ornament-chars` | `o@*` | символы игрушек |
| `-star` | `true` | звезда на макушке |
| `-blink` | `2` | период мигания игрушек, гирлянды и звезды в кадрах: `2` — вдвое реже частоты кадра, `1` — каждый кадр |
| `-height` | `0` | высота ёлки в строках: `0` — на всю высоту окна; явно заданная высота (минимум `3`) ограничивается размером терминала |
| `-countdown` | `false` | показывать обратный отсчёт до Нового года отдельной строкой под текстом |
| `-fireworks` | `false` | включить салюты по бокам от ёлки; без флага они сами загораются в Новый год (1 января) |
| `-no-sleep-lock` | `false` | не блокировать засыпание экрана |
| `-version` | `false` | показать версию и выйти |

Примеры:

```bash
./newyear-tree -text "С наступающим! СЧАСТЬЯ, ЗДОРОВЬЯ :D" -countdown
./newyear-tree -text "Счастья в новом году!" -speed 70ms
./newyear-tree -height 16   # фиксированная высота вместо авто
./newyear-tree -countdown -snow 150 -ornament-chars "★●◆"
./newyear-tree -fireworks   # салюты в любое время (без флага — в Новый год сами)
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

## Лицензия

GPL-3.0, см. [LICENSE](LICENSE).
