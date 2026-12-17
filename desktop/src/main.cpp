#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QProcess>
#include <QtWidgets>
#include <functional>

class Window : public QWidget {
  QProcess core, vpn;
  QByteArray buffer, vbuffer;
  QComboBox *profiles;
  QPushButton *power, *plus, *share, *remove;
  QLabel *state, *hint;
  QTextEdit *journal;
  int serial = 0;
  bool running = false, closing = false, installing = false;
  QHash<int, std::function<void(QJsonValue)>> callbacks;
  QString backend;
  void log(QString s) { journal->append(s.toHtmlEscaped()); }
  void fail(QString s) {
    log(s);
    QMessageBox::warning(this, "YggWire", s);
  }
  void controls() {
    profiles->setEnabled(!running && !installing);
    plus->setEnabled(!running && !installing);
    remove->setEnabled(!running && !installing);
    share->setEnabled(!installing);
    power->setEnabled(!installing);
  }
  void rpc(QString op, QJsonObject data, std::function<void(QJsonValue)> done) {
    data["id"] = ++serial;
    data["op"] = op;
    callbacks[serial] = done;
    core.write(QJsonDocument(data).toJson(QJsonDocument::Compact) + '\n');
  }
  void refresh() {
    rpc("list", {}, [this](QJsonValue v) {
      auto o = v.toObject();
      profiles->clear();
      for (auto p : o["profiles"].toArray())
        profiles->addItem(p.toObject()["name"].toString());
      profiles->setCurrentIndex(o["selected"].toInt());
    });
  }
  void consume(QProcess &p, QByteArray &bytes, bool isVPN) {
    bytes += p.readAllStandardOutput();
    int n;
    while ((n = bytes.indexOf('\n')) >= 0) {
      auto line = bytes.left(n);
      bytes.remove(0, n + 1);
      auto o = QJsonDocument::fromJson(line).object();
      if (o.isEmpty())
        continue;
      if (o.contains("error")) {
        if (isVPN) {
          state->setText("Не удалось подключиться");
          log(o["error"].toString());
        } else {
          installing = false;
          controls();
          callbacks.remove(o["id"].toInt());
          fail(o["error"].toString());
        }
        continue;
      }
      if (isVPN) {
        state->setText(o["text"].toString());
        power->setText(o["connected"].toBool() ? "⏻" : "⏻");
        power->setProperty("active", o["connected"].toBool());
        power->style()->unpolish(power);
        power->style()->polish(power);
        hint->setText(o["diagnostics"].toString());
      } else if (o["type"] == "progress") {
        state->setText(o["text"].toString());
        log(o["text"].toString());
      } else {
        int id = o["id"].toInt();
        if (callbacks.contains(id)) {
          auto f = callbacks.take(id);
          f(o["data"]);
        }
      }
    }
  }
  void connectVPN() {
    if (running) {
      state->setText("Отключение…");
      vpn.closeWriteChannel();
      return;
    }
    if (profiles->currentIndex() < 0) {
      add();
      return;
    }
    rpc("vpn", {{"index", profiles->currentIndex()}}, [this](QJsonValue v) {
      running = true;
      controls();
      state->setText("Ожидаем разрешение администратора…");
      vpn.start(QString::fromUtf8(YGGWIRE_PKEXEC), {backend, "--vpn"});
      if (!vpn.waitForStarted(3000)) {
        running = false;
        controls();
        fail("Не удалось запустить pkexec. Установите polkit и запустите агент "
             "авторизации.");
        return;
      }
      vpn.write(QJsonDocument(v.toObject()).toJson(QJsonDocument::Compact) +
                '\n');
    });
  }
  void add() {
    QMenu menu;
    auto import = menu.addAction("Импортировать ygg://");
    auto server = menu.addAction("Установить на сервер по SSH");
    auto a = menu.exec(plus->mapToGlobal(QPoint(0, plus->height())));
    if (a == import) {
      bool ok;
      auto link = QInputDialog::getMultiLineText(
          this, "Импорт подключения", "Вставьте полную ссылку ygg://", {}, &ok);
      if (ok)
        rpc("import", {{"link", link}}, [this](QJsonValue) { refresh(); });
    }
    if (a == server)
      serverForm();
  }
  void serverForm() {
    QDialog d(this);
    d.setWindowTitle("Установка YggWire на сервер");
    auto form = new QFormLayout(&d);
    QLineEdit name("Мой VPS"), host, user("root"), port("22"), password,
        keypass, sudopass;
    QPlainTextEdit key, peers;
    password.setEchoMode(QLineEdit::Password);
    keypass.setEchoMode(QLineEdit::Password);
    sudopass.setEchoMode(QLineEdit::Password);
    key.setPlaceholderText("-----BEGIN OPENSSH PRIVATE KEY-----");
    key.setMaximumHeight(100);
    peers.setPlainText("tcp://ygg-msk-1.averyan.ru:8363");
    peers.setMaximumHeight(80);
    form->addRow("Название", &name);
    form->addRow("IP / домен / Ygg IPv6", &host);
    form->addRow("SSH порт", &port);
    form->addRow("Пользователь", &user);
    form->addRow("Пароль SSH", &password);
    form->addRow("Или приватный ключ", &key);
    auto file = new QPushButton("Прочитать ключ из файла…");
    form->addRow(file);
    QObject::connect(file, &QPushButton::clicked, [&] {
      auto path = QFileDialog::getOpenFileName(&d, "Приватный ключ");
      if (path.isEmpty())
        return;
      QFile f(path);
      if (f.open(QIODevice::ReadOnly) && f.size() < 1024 * 1024)
        key.setPlainText(QString::fromUtf8(f.readAll()));
    });
    form->addRow("Пароль ключа", &keypass);
    form->addRow("Пароль sudo (если нужен)", &sudopass);
    form->addRow("Пиры Yggdrasil", &peers);
    auto info = new QLabel(
        "VPS: Debian / Ubuntu, root или sudo.\nБудут установлены Yggdrasil и "
        "отдельный WireGuard.\nУчётные данные SSH не сохраняются.");
    form->addRow(info);
    auto buttons =
        new QDialogButtonBox(QDialogButtonBox::Ok | QDialogButtonBox::Cancel);
    buttons->button(QDialogButtonBox::Ok)->setText("Продолжить");
    form->addRow(buttons);
    QObject::connect(buttons, &QDialogButtonBox::accepted, &d,
                     &QDialog::accept);
    QObject::connect(buttons, &QDialogButtonBox::rejected, &d,
                     &QDialog::reject);
    if (d.exec() != QDialog::Accepted)
      return;
    QJsonArray list;
    for (auto p : peers.toPlainText().split('\n'))
      if (!p.trimmed().isEmpty())
        list.append(p.trimmed());
    QJsonObject req{{"name", name.text()},
                    {"host", host.text().trimmed()},
                    {"port", port.text().toInt()},
                    {"user", user.text().trimmed()},
                    {"password", password.text()},
                    {"private_key", key.toPlainText()},
                    {"key_password", keypass.text()},
                    {"sudo_password", sudopass.text()},
                    {"peers", list}};
    installing = true;
    controls();
    state->setText("Проверка SSH сервера…");
    rpc("fingerprint", {{"server", req}}, [this, req](QJsonValue fp) {
      auto answer = QMessageBox::question(
          this, "Проверка SSH сервера",
          req["host"].toString() + "\n\n" + fp.toString() +
              "\n\nСверьте отпечаток с сервером. Доверять этому ключу и "
              "установить YggWire?",
          QMessageBox::Yes | QMessageBox::No, QMessageBox::No);
      if (answer != QMessageBox::Yes) {
        installing = false;
        controls();
        state->setText("Не подключено");
        return;
      }
      state->setText("Установка на сервер…");
      rpc("install", {{"server", req}, {"approved", fp}}, [this](QJsonValue) {
        installing = false;
        controls();
        state->setText("Сервер готов");
        refresh();
        QMessageBox::information(
            this, "YggWire",
            "Подключение добавлено. Нажмите кнопку питания или экспортируйте "
            "ygg:// для другого устройства.");
      });
    });
  }

protected:
  void closeEvent(QCloseEvent *e) override {
    if (running) {
      closing = true;
      vpn.closeWriteChannel();
      state->setText("Отключение…");
      e->ignore();
      return;
    }
    core.closeWriteChannel();
    QWidget::closeEvent(e);
  }

public:
  Window() {
    setWindowTitle("YggWire · 0.1.0");
    resize(460, 720);
    backend = QDir(QCoreApplication::applicationDirPath())
                  .absoluteFilePath("../libexec/yggwire-core");
    if (!QFileInfo::exists(backend))
      backend = QDir(QCoreApplication::applicationDirPath())
                    .absoluteFilePath("yggwire-core");
    if (QFileInfo::exists(backend))
      backend = QFileInfo(backend).canonicalFilePath();
    auto l = new QVBoxLayout(this);
    l->setContentsMargins(32, 28, 32, 22);
    auto brand = new QLabel("YggWire");
    brand->setStyleSheet("font-size:32px;font-weight:600");
    l->addWidget(brand);
    l->addWidget(new QLabel("WireGuard через Yggdrasil"));
    l->addStretch();
    state = new QLabel("Не подключено");
    state->setAlignment(Qt::AlignCenter);
    state->setWordWrap(true);
    l->addWidget(state);
    power = new QPushButton("⏻");
    power->setObjectName("power");
    power->setFixedSize(180, 180);
    l->addWidget(power, 0, Qt::AlignCenter);
    plus = new QPushButton("+");
    plus->setFixedSize(52, 52);
    l->addWidget(plus, 0, Qt::AlignCenter);
    profiles = new QComboBox;
    l->addWidget(profiles);
    auto row = new QHBoxLayout;
    share = new QPushButton("Экспорт ygg://");
    remove = new QPushButton("Удалить");
    row->addWidget(share);
    row->addWidget(remove);
    l->addLayout(row);
    hint = new QLabel;
    hint->setWordWrap(true);
    hint->setMinimumHeight(76);
    hint->setStyleSheet("font-size:11px;color:#819b9f");
    l->addWidget(hint);
    l->addStretch();
    journal = new QTextEdit;
    journal->setReadOnly(true);
    journal->hide();
    auto logs = new QPushButton("Журнал");
    l->addWidget(logs);
    l->addWidget(journal);
    QObject::connect(logs, &QPushButton::clicked,
                     [this] { journal->setVisible(!journal->isVisible()); });
    l->addWidget(new QLabel("Yggdrasil встроен · TCP и UDP"), 0,
                 Qt::AlignCenter);
    QObject::connect(power, &QPushButton::clicked, [this] { connectVPN(); });
    QObject::connect(plus, &QPushButton::clicked, [this] { add(); });
    QObject::connect(remove, &QPushButton::clicked, [this] {
      if (profiles->currentIndex() < 0)
        return;
      if (QMessageBox::question(
              this, "Удалить профиль",
              "Удалить локальный профиль? Доступ на сервере сохранится.") ==
          QMessageBox::Yes)
        rpc("delete", {{"index", profiles->currentIndex()}},
            [this](QJsonValue) { refresh(); });
    });
    QObject::connect(share, &QPushButton::clicked, [this] {
      if (profiles->currentIndex() < 0)
        return;
      rpc("export", {{"index", profiles->currentIndex()}},
          [this](QJsonValue link) {
            QDialog d(this);
            d.setWindowTitle("Ключ подключения ygg://");
            auto l = new QVBoxLayout(&d);
            l->addWidget(
                new QLabel("Полная ссылка даёт доступ к VPN.\nОдин профиль "
                           "используйте на одном устройстве одновременно."));
            auto text = new QPlainTextEdit(link.toString());
            text->setReadOnly(true);
            l->addWidget(text);
            auto b = new QPushButton("Копировать");
            l->addWidget(b);
            QObject::connect(b, &QPushButton::clicked, [link] {
              QApplication::clipboard()->setText(link.toString());
            });
            d.resize(620, 260);
            d.exec();
          });
    });
    QObject::connect(&core, &QProcess::readyReadStandardOutput,
                     [this] { consume(core, buffer, false); });
    QObject::connect(&vpn, &QProcess::readyReadStandardOutput,
                     [this] { consume(vpn, vbuffer, true); });
    QObject::connect(&vpn,
                     qOverload<int, QProcess::ExitStatus>(&QProcess::finished),
                     [this](int code, QProcess::ExitStatus) {
                       running = false;
                       controls();
                       power->setProperty("active", false);
                       power->style()->unpolish(power);
                       power->style()->polish(power);
                       if (code == 0)
                         state->setText("Не подключено");
                       else {
                         state->setText("Не удалось подключиться");
                         log(QString::fromUtf8(vpn.readAllStandardError()));
                       }
                       if (closing)
                         close();
                     });
    QObject::connect(&core,
                     qOverload<int, QProcess::ExitStatus>(&QProcess::finished),
                     [this](int c, QProcess::ExitStatus) {
                       if (c)
                         fail("Ядро остановилось: " +
                              QString::fromUtf8(core.readAllStandardError()));
                     });
    core.start(backend);
    if (core.waitForStarted(3000))
      refresh();
    else
      QTimer::singleShot(0, this, [this] { fail("Не найден yggwire-core"); });
  }
};
int main(int argc, char **argv) {
  QApplication app(argc, argv);
  app.setApplicationName("YggWire");
  app.setStyle("Fusion");
  app.setStyleSheet(
      "QWidget{background:#0e191d;color:#e7f3f0;font:15px 'DejaVu Sans'} "
      "QPushButton,QComboBox,QLineEdit,QPlainTextEdit,QTextEdit{background:#"
      "14272c;border:1px solid #294047;border-radius:10px;padding:9px} "
      "QPushButton:hover{border-color:#46e5cf} "
      "QPushButton:disabled{color:#60777b} "
      "QPushButton#power{border-radius:90px;background:#103a3f;color:#46e5cf;"
      "font-size:76px;border:3px solid #294f53} "
      "QPushButton#power[active=true]{background:#46e5cf;color:#0e191d} "
      "QLabel{background:transparent} QMenu{background:#14272c} "
      "QMenu::item:selected{background:#23545b}");
  Window w;
  w.show();
  if (app.arguments().contains("--smoke-test"))
    QTimer::singleShot(800, [&] {
      w.grab().save("/tmp/yggwire-linux-preview.png");
      app.quit();
    });
  return app.exec();
}
