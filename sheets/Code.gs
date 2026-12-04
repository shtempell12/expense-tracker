/**
 * Google Таблица как интерфейс к Expense Tracker API.
 *
 * Листы (создаются сами пунктом меню «Траты → Подготовить листы»):
 *   Транзакции — Дата | Категория | Сумма | Описание | Статус
 *   Бюджеты    — Категория | Лимит | Статус
 *   Отчёт      — заполняется из GET /api/reports/summary
 *   Из системы — все траты из базы (GET /api/transactions)
 *
 * Скрипт логинится в API (POST /api/auth/login), хранит JWT в свойствах
 * пользователя и при 401 перелогинивается сам.
 */

var SHEET_TX = 'Транзакции';
var SHEET_BUDGETS = 'Бюджеты';
var SHEET_REPORT = 'Отчёт';
var SHEET_ALL = 'Из системы';

// ---------- меню ----------

function onOpen() {
  SpreadsheetApp.getUi()
    .createMenu('Траты')
    .addItem('1. Настроить подключение', 'setupConnection')
    .addItem('2. Подготовить листы', 'prepareSheets')
    .addSeparator()
    .addItem('Отправить новые транзакции', 'sendTransactions')
    .addItem('Отправить бюджеты', 'sendBudgets')
    .addSeparator()
    .addItem('Отчёт за текущий месяц', 'reportCurrentMonth')
    .addItem('Отчёт за период…', 'reportForPeriod')
    .addItem('Загрузить все траты из системы', 'loadAllTransactions')
    .addSeparator()
    .addItem('Включить автоотправку при вводе', 'enableAutoSend')
    .addItem('Выключить автоотправку', 'disableAutoSend')
    .addItem('Проверить подключение', 'checkConnection')
    .addToUi();
}

// ---------- настройки и авторизация ----------

function props_() {
  return PropertiesService.getUserProperties();
}

function setupConnection() {
  var ui = SpreadsheetApp.getUi();
  var p = props_();

  var url = ui.prompt('Адрес API',
    'Публичный адрес gateway, например https://xxxx.trycloudflare.com\n(сейчас: ' + (p.getProperty('API_URL') || 'не задан') + ')',
    ui.ButtonSet.OK_CANCEL);
  if (url.getSelectedButton() !== ui.Button.OK) return;
  var email = ui.prompt('Email', 'Email пользователя API (если его нет — зарегистрируем)', ui.ButtonSet.OK_CANCEL);
  if (email.getSelectedButton() !== ui.Button.OK) return;
  var password = ui.prompt('Пароль', 'Пароль (от 8 символов). Хранится только в ваших свойствах скрипта.', ui.ButtonSet.OK_CANCEL);
  if (password.getSelectedButton() !== ui.Button.OK) return;

  p.setProperties({
    API_URL: url.getResponseText().trim().replace(/\/+$/, ''),
    EMAIL: email.getResponseText().trim(),
    PASSWORD: password.getResponseText()
  });
  p.deleteProperty('TOKEN');

  // пробуем войти, если пользователя нет — регистрируем
  var res = login_();
  if (res.code === 401) {
    var reg = request_('post', '/api/auth/register', { email: p.getProperty('EMAIL'), password: p.getProperty('PASSWORD') }, false);
    if (reg.code !== 201) {
      ui.alert('Не удалось зарегистрироваться: ' + reg.error);
      return;
    }
    res = login_();
  }
  if (res.code !== 200) {
    ui.alert('Не удалось войти: ' + res.error);
    return;
  }
  ui.alert('Подключено к ' + p.getProperty('API_URL') + ' как ' + p.getProperty('EMAIL'));
}

function login_() {
  var p = props_();
  var res = request_('post', '/api/auth/login', { email: p.getProperty('EMAIL'), password: p.getProperty('PASSWORD') }, false);
  if (res.code === 200) {
    p.setProperty('TOKEN', res.body.access_token);
  }
  return res;
}

/**
 * HTTP-запрос к API. Возвращает {code, body, error}.
 * auth = true — с токеном; при 401 один раз перелогинивается и повторяет.
 */
function request_(method, path, payload, auth, retried) {
  var p = props_();
  var base = p.getProperty('API_URL');
  if (!base) throw new Error('Сначала «Траты → Настроить подключение»');

  var options = {
    method: method,
    muteHttpExceptions: true,
    headers: {}
  };
  if (payload !== undefined && payload !== null) {
    options.contentType = 'application/json';
    options.payload = JSON.stringify(payload);
  }
  if (auth) {
    if (!p.getProperty('TOKEN')) login_();
    options.headers.Authorization = 'Bearer ' + p.getProperty('TOKEN');
  }

  var resp = UrlFetchApp.fetch(base + path, options);
  var code = resp.getResponseCode();
  var text = resp.getContentText();
  var body = null;
  try { body = JSON.parse(text); } catch (e) { body = text; }

  if (auth && code === 401 && !retried) {
    p.deleteProperty('TOKEN');
    if (login_().code === 200) return request_(method, path, payload, auth, true);
  }
  var error = (body && body.error) ? body.error : (code >= 400 ? ('HTTP ' + code) : '');
  return { code: code, body: body, error: error };
}

function checkConnection() {
  var ready = request_('get', '/ready', null, false);
  var budgets = request_('get', '/api/budgets', null, true);
  SpreadsheetApp.getUi().alert(
    '/ready: ' + ready.code + ' ' + JSON.stringify(ready.body) + '\n' +
    '/api/budgets (с токеном): ' + budgets.code + (budgets.error ? ' ' + budgets.error : ' ок'));
}

// ---------- листы ----------

function sheet_(name, header) {
  var ss = SpreadsheetApp.getActive();
  var sh = ss.getSheetByName(name) || ss.insertSheet(name);
  if (header && sh.getLastRow() === 0) {
    sh.appendRow(header);
    sh.getRange(1, 1, 1, header.length).setFontWeight('bold');
    sh.setFrozenRows(1);
  }
  return sh;
}

function prepareSheets() {
  var tx = sheet_(SHEET_TX, ['Дата', 'Категория', 'Сумма', 'Описание', 'Статус']);
  tx.getRange('A2:A').setNumberFormat('yyyy-mm-dd');
  tx.getRange('C2:C').setNumberFormat('0.00');
  sheet_(SHEET_BUDGETS, ['Категория', 'Лимит', 'Статус']);
  sheet_(SHEET_REPORT);
  sheet_(SHEET_ALL);
  SpreadsheetApp.getUi().alert('Листы готовы. Вносите траты на лист «' + SHEET_TX + '».');
}

function fmtDate_(v) {
  if (Object.prototype.toString.call(v) === '[object Date]') {
    return Utilities.formatDate(v, Session.getScriptTimeZone(), 'yyyy-MM-dd');
  }
  var s = String(v).trim();
  var m = s.match(/^(\d{2})\.(\d{2})\.(\d{4})$/); // 01.12.2026
  return m ? m[3] + '-' + m[2] + '-' + m[1] : s;
}

function toNumber_(v) {
  if (typeof v === 'number') return v;
  return Number(String(v).replace(/\s/g, '').replace(',', '.'));
}

// ---------- транзакции ----------

/** Строки «Транзакций» с заполненными данными и пустым статусом. */
function pendingRows_() {
  var sh = sheet_(SHEET_TX);
  var last = sh.getLastRow();
  if (last < 2) return { sheet: sh, rows: [] };
  var values = sh.getRange(2, 1, last - 1, 5).getValues();
  var rows = [];
  values.forEach(function (r, i) {
    var filled = r[0] !== '' && r[1] !== '' && r[2] !== '';
    if (filled && r[4] === '') {
      rows.push({
        row: i + 2,
        tx: { date: fmtDate_(r[0]), category: String(r[1]).trim(), amount: toNumber_(r[2]), description: String(r[3]) }
      });
    }
  });
  return { sheet: sh, rows: rows };
}

/** Все новые строки одним запросом POST /api/transactions/bulk. */
function sendTransactions() {
  var p = pendingRows_();
  if (p.rows.length === 0) {
    SpreadsheetApp.getActive().toast('Новых транзакций нет');
    return;
  }
  var res = request_('post', '/api/transactions/bulk', p.rows.map(function (r) { return r.tx; }), true);
  var summary = res.code === 504 ? res.body.partial : res.body;
  if (res.code !== 200 && res.code !== 504) {
    SpreadsheetApp.getUi().alert('Ошибка: ' + res.error);
    return;
  }

  var errByIndex = {};
  (summary.errors || []).forEach(function (e) { errByIndex[e.index] = e.error; });
  p.rows.forEach(function (r, i) {
    var cell = p.sheet.getRange(r.row, 5);
    if (errByIndex[i]) {
      cell.setValue('✗ ' + errByIndex[i]).setFontColor('#c62828');
    } else if (res.code === 200) {
      cell.setValue('✓ сохранено').setFontColor('#2e7d32');
    }
  });
  SpreadsheetApp.getActive().toast('Принято ' + summary.accepted + ' из ' + summary.total +
    (res.code === 504 ? ' (таймаут, отправьте ещё раз)' : ''), 'Транзакции', 5);
}

/** Одна строка через POST /api/transactions (для автоотправки). */
function sendRow_(sheet, row) {
  var r = sheet.getRange(row, 1, 1, 5).getValues()[0];
  if (r[0] === '' || r[1] === '' || r[2] === '' || r[4] !== '') return;
  var res = request_('post', '/api/transactions', {
    date: fmtDate_(r[0]), category: String(r[1]).trim(), amount: toNumber_(r[2]), description: String(r[3])
  }, true);
  var cell = sheet.getRange(row, 5);
  if (res.code === 201) {
    cell.setValue('✓ id ' + res.body.id).setFontColor('#2e7d32');
  } else {
    cell.setValue('✗ ' + res.error).setFontColor('#c62828');
  }
}

// ---------- бюджеты ----------

function sendBudgets() {
  var sh = sheet_(SHEET_BUDGETS);
  var last = sh.getLastRow();
  if (last < 2) {
    SpreadsheetApp.getActive().toast('Лист «Бюджеты» пуст');
    return;
  }
  var values = sh.getRange(2, 1, last - 1, 2).getValues();
  var ok = 0;
  values.forEach(function (r, i) {
    if (r[0] === '' || r[1] === '') return;
    var res = request_('post', '/api/budgets', { category: String(r[0]).trim(), limit: toNumber_(r[1]) }, true);
    var cell = sh.getRange(i + 2, 3);
    if (res.code === 201) {
      ok++;
      cell.setValue('✓ сохранён').setFontColor('#2e7d32');
    } else {
      cell.setValue('✗ ' + res.error).setFontColor('#c62828');
    }
  });
  SpreadsheetApp.getActive().toast('Сохранено бюджетов: ' + ok, 'Бюджеты', 5);
}

// ---------- отчёт ----------

function reportCurrentMonth() {
  var now = new Date();
  var tz = Session.getScriptTimeZone();
  var from = Utilities.formatDate(new Date(now.getFullYear(), now.getMonth(), 1), tz, 'yyyy-MM-dd');
  var to = Utilities.formatDate(new Date(now.getFullYear(), now.getMonth() + 1, 0), tz, 'yyyy-MM-dd');
  writeReport_(from, to);
}

function reportForPeriod() {
  var ui = SpreadsheetApp.getUi();
  var from = ui.prompt('Отчёт', 'С какой даты (YYYY-MM-DD)?', ui.ButtonSet.OK_CANCEL);
  if (from.getSelectedButton() !== ui.Button.OK) return;
  var to = ui.prompt('Отчёт', 'По какую дату (YYYY-MM-DD)?', ui.ButtonSet.OK_CANCEL);
  if (to.getSelectedButton() !== ui.Button.OK) return;
  writeReport_(from.getResponseText().trim(), to.getResponseText().trim());
}

function writeReport_(from, to) {
  var res = request_('get', '/api/reports/summary?from=' + encodeURIComponent(from) + '&to=' + encodeURIComponent(to), null, true);
  if (res.code !== 200) {
    SpreadsheetApp.getUi().alert('Отчёт не получен: ' + res.error);
    return;
  }
  var rep = res.body;
  var sh = sheet_(SHEET_REPORT);
  sh.clear();
  sh.getCharts().forEach(function (c) { sh.removeChart(c); });

  sh.getRange('A1').setValue('Отчёт по тратам').setFontWeight('bold').setFontSize(14);
  sh.getRange('A2:B4').setValues([
    ['Период', rep.from + ' — ' + rep.to],
    ['Итого потрачено', rep.total],
    ['Обновлён', new Date()]
  ]);
  sh.getRange('B3').setNumberFormat('#,##0.00');

  var header = [['Категория', 'Потрачено', 'Бюджет', '% бюджета', 'Остаток']];
  sh.getRange(6, 1, 1, 5).setValues(header).setFontWeight('bold');
  var rows = (rep.categories || []).map(function (c) {
    return [c.category, c.spent, c.limit || '', c.limit ? c.percent / 100 : '', c.limit ? c.limit - c.spent : ''];
  });
  if (rows.length === 0) {
    sh.getRange('A7').setValue('За период трат нет');
    return;
  }
  sh.getRange(7, 1, rows.length, 5).setValues(rows);
  sh.getRange(7, 2, rows.length, 2).setNumberFormat('#,##0.00');
  sh.getRange(7, 4, rows.length, 1).setNumberFormat('0%');
  sh.getRange(7, 5, rows.length, 1).setNumberFormat('#,##0.00');

  // подсветка: бюджет выбран больше чем на 80% — жёлтым, превышен — красным
  rows.forEach(function (r, i) {
    if (r[3] === '') return;
    var color = r[3] >= 1 ? '#ffcdd2' : (r[3] >= 0.8 ? '#fff9c4' : null);
    if (color) sh.getRange(7 + i, 1, 1, 5).setBackground(color);
  });
  sh.autoResizeColumns(1, 5);

  var chart = sh.newChart()
    .setChartType(Charts.ChartType.PIE)
    .addRange(sh.getRange(6, 1, rows.length + 1, 2))
    .setPosition(6, 7, 0, 0)
    .setOption('title', 'Траты по категориям')
    .build();
  sh.insertChart(chart);

  SpreadsheetApp.getActive().setActiveSheet(sh);
  SpreadsheetApp.getActive().toast('Итого ' + rep.total, 'Отчёт ' + from + ' — ' + to, 5);
}

function loadAllTransactions() {
  var res = request_('get', '/api/transactions', null, true);
  if (res.code !== 200) {
    SpreadsheetApp.getUi().alert('Ошибка: ' + res.error);
    return;
  }
  var sh = sheet_(SHEET_ALL);
  sh.clear();
  var rows = [['id', 'Дата', 'Категория', 'Сумма', 'Описание']].concat(res.body.map(function (t) {
    return [t.id, t.date, t.category, t.amount, t.description];
  }));
  sh.getRange(1, 1, rows.length, 5).setValues(rows);
  sh.getRange(1, 1, 1, 5).setFontWeight('bold');
  sh.setFrozenRows(1);
  sh.autoResizeColumns(1, 5);
  SpreadsheetApp.getActive().toast('Загружено трат: ' + res.body.length);
}

// ---------- автоотправка ----------

/**
 * Устанавливаемый триггер на редактирование (простой onEdit не может ходить
 * в интернет). Как только в строке «Транзакций» заполнены дата, категория и
 * сумма, строка уходит в API, в «Статус» пишется результат.
 */
function enableAutoSend() {
  disableAutoSend();
  ScriptApp.newTrigger('onEditSend').forSpreadsheet(SpreadsheetApp.getActive()).onEdit().create();
  SpreadsheetApp.getUi().alert('Автоотправка включена: заполните дату, категорию и сумму — строка уйдёт в систему сама.');
}

function disableAutoSend() {
  ScriptApp.getProjectTriggers().forEach(function (t) {
    if (t.getHandlerFunction() === 'onEditSend') ScriptApp.deleteTrigger(t);
  });
}

function onEditSend(e) {
  var sh = e.range.getSheet();
  if (sh.getName() !== SHEET_TX || e.range.getRow() < 2 || e.range.getColumn() > 4) return;
  for (var row = e.range.getRow(); row <= e.range.getLastRow(); row++) {
    sendRow_(sh, row);
  }
}
