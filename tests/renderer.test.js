const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const test = require('node:test');
const vm = require('node:vm');

const read = file => fs.readFileSync(path.join(__dirname, '../src/renderer', file), 'utf8');
const source = read('renderer.js');

test('HTML references, SVG symbols and flat styles', () => {
  const html = read('index.html');
  const ids = [...html.matchAll(/\bid="([^"]+)"/g)].map(m => m[1]);
  const known = new Set(ids);
  assert.equal(known.size, ids.length, 'duplicate id');
  for (const [, id] of source.matchAll(/\b(?:el|createDropdown)\(['"]([^'"]+)['"]/g)) assert.ok(known.has(id), id);
  for (const [, id] of html.matchAll(/<use\b[^>]*href="#([^"]+)"/g)) assert.ok(known.has(id), id);
  for (const [, id] of source.matchAll(/['"]#(ico-[\w-]+)['"]/g)) assert.ok(known.has(id), id);
  assert.doesNotMatch(read('styles.css'), /gradient\(|inset /i);
});

// Evaluate the renderer without mounting the app or connecting to the bridge.
function renderer() {
  const context = vm.createContext({
    document: { hidden: false, hasFocus: () => true },
    window: { matchMedia: () => ({ matches: false }) },
    setTimeout: () => 1,
  });
  const run = script => vm.runInContext(script, context);
  run(source.slice(0, source.lastIndexOf('init().catch(')));
  return run;
}

test('split log lines and stack traces keep their level', () => {
  const run = renderer();
  run('appendLog("[Launcher] init\\n[INFO] ok\\n[Main/WARN] warning\\n[ER")');
  run('appendLog("ROR] boom\\n   at stack\\n[INFO] next")');
  assert.equal(run("logFilter = 'ERROR'; visibleLogs()"), '[ERROR] boom\n   at stack');
  assert.equal(run("logFilter = 'Launcher'; visibleLogs()"), '[Launcher] init');
  assert.equal(run("logFilter = 'WARN'; visibleLogs()"), '[Main/WARN] warning');
});

test('snow respects focus, visibility, game and reduced motion', () => {
  const run = renderer();
  run(`
    snowController.start = () => snowController.running = true;
    snowController.stop = () => snowController.running = false;
  `);
  for (const mode of ['light', 'blizzard']) {
    run("state.snowMode = '" + mode + "'");
    for (const condition of ['state.isGameRunning', 'document.hidden', 'reducedMotion.matches', '!state.windowActive']) {
      assert.equal(run('syncSnowRuntime(); snowController.running'), true);
      const flag = condition.replace('!', '');
      run(flag + ' = ' + !condition.startsWith('!'));
      assert.equal(run('syncSnowRuntime(); snowController.running'), false, condition);
      run(flag + ' = ' + condition.startsWith('!'));
    }
  }
  assert.equal(run("state.snowMode = 'off'; syncSnowRuntime(); snowController.running"), false);
});

test('local landscape transitions and launch countdown', () => {
  const run = renderer();
  run('const panel = {dataset: {}}; document.getElementById = () => panel');
  for (const [hour, phase] of [[5,'night'], [6,'morning'], [10,'day'], [17,'sunset'], [21,'night']]) {
    assert.equal(run('Date.prototype.getHours = () => ' + hour + '; updateLandscape(); panel.dataset.time'), phase);
  }
  assert.equal(run('formatCountdownParts(SERVER_LAUNCH_AT_MS - 1).seconds'), '01');
  assert.ok(run('formatCountdownParts(SERVER_LAUNCH_AT_MS).launched'));
});
