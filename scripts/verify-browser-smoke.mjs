// Mutation checks of the real E2E assertions. Requires the same disposable stack as browser-smoke.mjs.
import {readFile, mkdtemp, writeFile, rm} from 'node:fs/promises';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {spawnSync} from 'node:child_process';
const source = await readFile(new URL('./browser-smoke.mjs', import.meta.url), 'utf8');
const directory = await mkdtemp(join(tmpdir(), 'santa-smoke-verification-'));
function replaceOnce(source, from, to) {
    if (source.split(from).length !== 2) throw new Error('Mutation anchor missing or ambiguous: ' + from);
    return source.replace(from, to);
}
// Run one complete game for each mutation, using identical production assertions.
const oneGame = replaceOnce(source,
    "        console.log('PASS: ' + label + ' create/configure/native draw/private assignments/close/persisted graph/participant');",
    "        console.log('BASELINE PASS'); ws.close(); await fetch(cdp + '/json/close/' + tab.id); process.exit(0);");
const cases = [
    ['baseline', null, null],
    ['wrong list recipient', `document.querySelector('[data-recipient]').textContent = 'Wrong recipient'`, 'results differ from personal assignments'],
    ['wrong arrow destination', `const edge = document.querySelector('path[data-from]'); edge.dataset.to = edge.dataset.from`, 'results differ from personal assignments'],
    ['missing cards', `document.querySelectorAll('[data-node]').forEach(node => node.remove())`, 'results differ from personal assignments'],
    ['wrong card label', `document.querySelector('.gift-node').textContent = 'Wrong label'`, 'results differ from personal assignments'],
    ['empty arrow geometry', `document.querySelector('path[data-from]').setAttribute('d', '')`, 'results differ from personal assignments'],
    ['reversed line geometry', `const edge = document.querySelector('path[data-from]'); const start = edge.getPointAtLength(0); const end = edge.getPointAtLength(edge.getTotalLength()); edge.setAttribute('d', 'M' + end.x + ' ' + end.y + ' L' + start.x + ' ' + start.y)`, 'results differ from personal assignments'],
    ['hidden graph', `document.querySelector('.gift-graph-window').style.visibility = 'hidden'`, 'results differ from personal assignments'],
    ['exclusions lost', null, 'saved configuration differs'],
    ['configure never submitted', null, 'Browser condition timed out'],
];
for (const name of process.argv.slice(2)) {
    if (!cases.some(test => test[0] === name)) throw new Error('Unknown mutation: ' + name);
}
try {
    for (const [name, mutation, expectedError] of cases) {
        if (process.argv.length > 2 && name !== 'baseline' && !process.argv.slice(2).includes(name)) continue;
        let test = oneGame;
        if (mutation) test = replaceOnce(test, '            const result = await evaluate(`(() => {',
            `            await evaluate(${JSON.stringify(mutation)});\n            const result = await evaluate(\`(() => {`);
        if (name === 'exclusions lost') {
            test = replaceOnce(test, 'for (const restricted of [false, true])', 'for (const restricted of [true])');
            test = replaceOnce(test, "exclusions: exclusions.map(([a, b]) => emails[a] + ', ' + emails[b]).join('\\n')", "exclusions: ''");
        }
        if (name === 'configure never submitted') test = replaceOnce(test,
            'form.requestSubmit();', "if (!form.action.endsWith('/configure')) form.requestSubmit();");
        const path = join(directory, 'case.mjs');
        await writeFile(path, test);
        const result = spawnSync(process.execPath, [path], {
            env: {...process.env, SANTA_GIFT_GRAPH_ONLY: '1', SANTA_GIFT_GRAPH_EXTENDED: '0'}, encoding: 'utf8', timeout: 180000,
        });
        const output = result.stdout + result.stderr;
        if (result.error || (expectedError ? result.status === 0 || !output.includes(expectedError) : result.status !== 0 || !output.includes('BASELINE PASS'))) {
            throw new Error(`${name}: unexpected outcome (status ${result.status})\n${result.error ?? ''}\n${output}`);
        }
        console.log(`PASS: ${name}: ${expectedError ? 'test rejected the fault' : 'real complete game passed'}`);
    }
} finally {
    await rm(directory, {recursive: true, force: true});
}
