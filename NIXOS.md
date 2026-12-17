# YggWire для NixOS

Нативный Qt6-клиент WireGuard поверх встроенного Yggdrasil. Репозиторий содержит
самостоятельный Nix-пакет и системный модуль. Копировать исходники в `/etc/nixos`
для установки из опубликованного репозитория не требуется.
Порт относится к **клиенту**. Установка сервера через SSH по-прежнему рассчитана
на Debian / Ubuntu; NixOS-сервер этим установщиком не настраивается.

## Установка в систему

Включите системный модуль: одного `nix profile install` недостаточно для настройки
DNS, системной группы и polkit. Запускайте GUI обычным пользователем; при подключении
клиент запрашивает пароль администратора через агент polkit вашего рабочего стола.
В GNOME / Plasma агент обычно уже запущен. Для минимальной сессии, например Sway,
запустите агент polkit средствами вашей конфигурации рабочего стола. Например,
агент пакета `pkgs.polkit_gnome` находится в
`libexec/polkit-gnome-authentication-agent-1`.

### Установка из удалённого репозитория

В примере `OWNER/REPOSITORY` — владелец и имя опубликованного GitHub-репозитория;
замените их реальными значениями. Это шаблон адреса, а не существующий репозиторий.
Файл `flake.nix` должен находиться в корне репозитория.

Добавьте input и модуль в существующий `/etc/nixos/flake.nix`:

```nix
{
  inputs.yggwire.url = "github:OWNER/REPOSITORY";

  outputs = { nixpkgs, yggwire, ... }: {
    nixosConfigurations.my-host = nixpkgs.lib.nixosSystem {
      system = "x86_64-linux"; # или aarch64-linux
      modules = [
        ./configuration.nix
        yggwire.nixosModules.default
        { services.yggwire.enable = true; }
      ];
    };
  };
}
```

Сохраните существующие inputs, модули, имя хоста и настройки своей системы.
Модуль сам выбирает пакет для архитектуры хоста из закреплённого набора nixpkgs
этого flake. При необходимости его можно заменить через `services.yggwire.package`.

```sh
sudo nixos-rebuild switch --flake /etc/nixos#my-host
yggwire
```

Nix сам скачает исходники и соберёт пакет в Nix store. Локальная папка проекта
не нужна. Для обновления: `nix flake update yggwire --flake /etc/nixos`, затем
повторите `nixos-rebuild switch`. Версия источника закрепляется в вашем `flake.lock`.

Для запуска GUI без установки системного модуля:

```sh
nix run github:OWNER/REPOSITORY
```

Для VPN-подключения на NixOS всё равно нужен модуль, описанный выше.

### Локальная разработка без flakes

Для разработки пакет по-прежнему можно подключить из локальной копии:

```nix
{
  imports = [ /absolute/path/to/YggWire-Nix/nix/module.nix ];
  services.yggwire.enable = true;
}
```

Этот способ использует ваш `nixpkgs`: нужен Go **1.26 или новее**, Qt6 и
`lib.fileset`. Для обычной установки используйте удалённый flake выше.

## Публикация пакета

Загрузите содержимое `YggWire-Nix` в корень репозитория, включая `flake.lock`,
`nix`, `cmd`, `core`, `third_party`, `desktop` и `licenses`. Каталоги сборки,
профили и ключи пользователя для публикации не нужны.

Для раздачи через обычный HTTPS-сервер можно создать архив:

```sh
python3 scripts/package-nix-source.py
```

Архив `dist/yggwire-nix-0.1.0.tar.gz` содержит готовое дерево flake;
контрольная сумма находится в `dist/SHA256SUMS`. После размещения архива
можно указать его HTTPS-адрес в `inputs.yggwire.url` вместо GitHub-адреса.
Публикация такого flake позволяет устанавливать Nix-пакет по сети; добавление
в общий `nixpkgs` и предоставление бинарного кеша выполняются отдельно.

## Что настраивает модуль

* Устанавливает GUI, backend, desktop-файл, иконку и политику polkit.
* Объявляет системную группу `yggwire` и загружает модуль ядра `tun`.
* Включает `systemd-resolved`; для NetworkManager выбирает DNS backend
  `systemd-resolved`. Явно заданный несовместимый DNS backend вызывает понятную
  ошибку проверки конфигурации. Интерфейс `yggwire0` исключается из управления
  NetworkManager: его жизненным циклом управляет сам клиент.
* Устанавливает `net.ipv4.conf.all.src_valid_mark = 1` и по умолчанию выбирает
  `networking.firewall.checkReversePath = "loose"` для маршрутизации VPN.

Группу не нужно добавлять обычному пользователю: backend использует её для
маркировки собственных соединений. Подключение включается кнопкой в GUI;
модуль не создаёт постоянно работающий VPN-сервис.

Привилегированный backend получает фиксированный PATH из Nix store, даже после
очистки окружения в `pkexec`. GUI обращается к `/run/wrappers/bin/pkexec`.
Политика требует авторизации администратора при запуске VPN.

На NixOS клиент настраивает DNS только через `resolvectl` для `yggwire0`:
DNS профиля, домен маршрутизации `~.` и default-route. При отключении выполняется
`resolvectl revert`; `/etc/resolv.conf` не переименовывается и резервная копия
не создаётся. Если resolved недоступен, подключение прекращается до создания TUN.
На остальных Linux сохранён исходный fallback с восстановлением resolv.conf.

## Сборка и проверки

Из этой папки, без установки на хост:

```sh
nix build .
nix flake check .
```

Flake закрепляет nixpkgs в `flake.lock`; Go-зависимости проверяются по `go.sum`
и `vendorHash`. Собираются backend и Qt6 GUI с X11 / Wayland-плагинами, AppImage
и FUSE не нужны. `nix run .` запускает GUI; для подключения нужен включённый
системный модуль. Первая сборка требует доступа к источникам и Nix binary cache.

Дополнительный загрузочный тест в NixOS VM (x86_64):

```sh
nix build .#nixosTests.smoke
```

VM проверяет системную группу, TUN, policy polkit, запуск backend с пустым
окружением, GUI в offscreen-режиме и настройку/снятие link DNS в resolved.
Этот тест не подключается к VPS. Проверки Go включают сетевой обмен через два
встроенных узла Yggdrasil/WireGuard, отказ без resolved на NixOS и откат DNS.

Для разработки вне Nix:

```sh
go test ./core/... ./cmd/...
python3 -m unittest discover -s tests -v
cmake -S desktop -B desktop/build -G Ninja -DCMAKE_BUILD_TYPE=Release
cmake --build desktop/build
```

### Результаты проверки порта

Проверено 15 декабря 2026 года на x86_64 Linux через временный Nix:

* Нативная Nix-сборка и `nix flake check` прошли, включая тесты Go и проверки
  модуля с NetworkManager, networkd и несовместимой конфигурацией DNS.
* GUI из Nix-пакета запущен с `QT_QPA_PLATFORM=offscreen`; окно отрисовано,
  backend загрузился и создал новое хранилище профилей в тестовом каталоге.
* Установленный backend запущен с очищенным окружением: JSON RPC работает,
  `ip`, `nft`, `sysctl`, `resolvectl` и `groupadd` доступны по фиксированному PATH.
  Проверены путь helper и требование `auth_admin` в установленной политике polkit.
* Три Python-теста серверного установщика прошли. Вычисление flake и проверок
  модуля для aarch64-linux прошли; ARM-бинарные файлы здесь не собирались.
* Конфигурация NixOS VM успешно вычисляется, но сама VM не запускалась:
  в окружении нет `/dev/kvm`. Авторизация polkit в реальной сессии рабочего стола
  и VPN-подключение к VPS на NixOS требуют проверки на целевой машине.

## Диагностика

```sh
systemctl status systemd-resolved
resolvectl status
getent group yggwire
```

При активном VPN: `resolvectl status yggwire0`. При отключённом VPN интерфейс
должен исчезнуть. Профили хранятся в `~/.config/YggWire`, формат `ygg://` сохранён.
Перед запуском отключите другие VPN: исходные проверки конфликтов WireGuard,
маршрутов и таблицы nftables сохранены.

Если ранее использовался AppImage и осталась
`/etc/.yggwire-resolv.conf.original`, сначала закройте старый клиент и восстановите
его DNS по [README](README.md), затем примените конфигурацию NixOS. Новый пакет
не удаляет ресурсы чужого или ещё работающего сеанса.

Наличие более специфичных DNS routing domains в вашей сети или DNS, заданного
самим приложением (например, DoH в браузере), может менять выбор резолвера.
Постоянный kill switch и автоматическое восстановление после SIGKILL не добавлены.

Справочники: [Go-пакеты в nixpkgs](https://nixos.org/manual/nixpkgs/unstable/#sec-language-go),
[Qt в nixpkgs](https://nixos.org/manual/nixpkgs/unstable/#sec-language-qt),
[firewall NixOS](https://wiki.nixos.org/wiki/Firewall).
