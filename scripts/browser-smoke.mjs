// Node 24+, Chrome --headless --remote-debugging-port=9224.
import { mkdir, writeFile } from 'node:fs/promises';
import { randomUUID } from 'node:crypto';
const base = process.env.SANTA_TEST_URL ?? 'http://127.0.0.1:5080';
const cdp = process.env.SANTA_CDP_URL ?? 'http://127.0.0.1:9224';
const tab = await (await fetch(cdp + '/json/new?about:blank', {method: 'PUT'})).json();
const ws = new WebSocket(tab.webSocketDebuggerUrl);
await new Promise(resolve => ws.addEventListener('open',resolve,{once:true}));
let next = 0; const pending = new Map();
ws.addEventListener('message',e => { const m=JSON.parse(e.data); if (m.id && pending.has(m.id)) {
    const [resolve,reject]=pending.get(m.id);pending.delete(m.id);m.error?reject(new Error(JSON.stringify(m.error))):resolve(m.result);
}});
function call(method,params={}) { return new Promise((resolve,reject) => { const id=++next;pending.set(id,[resolve,reject]);ws.send(JSON.stringify({id,method,params})); }); }
async function evaluate(expression) { const r=await call('Runtime.evaluate',{expression,returnByValue:true,awaitPromise:true});if(r.exceptionDetails)throw new Error(JSON.stringify(r.exceptionDetails));return r.result.value; }
async function until(predicate) {
    const deadline=Date.now()+15000;
    while(Date.now()<deadline) { if(await predicate())return;await new Promise(r=>setTimeout(r,100)); }
    throw new Error('Browser condition timed out: '+await evaluate('document.body.innerText'));
}
async function documentToken() {
    const token = randomUUID();
    await evaluate(`window.__santaDocumentToken = ${JSON.stringify(token)}`);
    return token;
}
async function waitForDocument(token) {
    await until(() => evaluate(`window.__santaDocumentToken !== ${JSON.stringify(token)} && document.readyState === 'complete'`));
}
async function navigate(path) {
    const token = await documentToken();
    const result = await call('Page.navigate', {url: base + path});
    if (result.errorText) throw new Error('Navigation failed: ' + result.errorText);
    await waitForDocument(token);
}
async function form(action,fields,expected) {
    const token = await documentToken();
    await evaluate(`(() => {const form=document.querySelector('form[action="${action}"]');if(!form)throw new Error('Missing form');const fields=${JSON.stringify(fields)};for(const [key,value]of Object.entries(fields))form.elements.namedItem(key).value=value;form.requestSubmit();})()`);
    await waitForDocument(token);
    await until(async()=>await evaluate(`document.readyState === 'complete' && document.body.innerText.includes(${JSON.stringify(expected)})`));
}
const screenshotDir = process.env.SANTA_SCREENSHOT_DIR ?? '/tmp/santa-ui';
await mkdir(screenshotDir,{recursive:true});
async function reviewPage(name) {
    await evaluate('document.fonts.ready');
    if(!await evaluate(`document.fonts.check('16px "Golos Text"')`))throw new Error('Local font missing');
    for (const width of [360,390,768,1440]) {
        await call('Emulation.setDeviceMetricsOverride',{width,height:900,deviceScaleFactor:1,mobile:width<600});
        const problems = await evaluate(`(() => {
            const problems=[];
            const longTargets=[...document.querySelectorAll('h1,.game-title,.recipient-name,.recipient-email')];
            const originals=longTargets.map(el=>el.textContent);
            longTargets.forEach(el=>el.textContent='ДлинноеИмяБезПробелов'.repeat(12));
            if(document.documentElement.scrollWidth > innerWidth) problems.push('long content overflow');
            longTargets.forEach((el,i)=>el.textContent=originals[i]);
            if(document.documentElement.scrollWidth > innerWidth) problems.push('horizontal overflow');
            for(const input of document.querySelectorAll('input:not([type="hidden"]),textarea')) {
                if(!input.labels?.length) problems.push('unlabelled field: '+input.name);
            }
            for(const image of document.images) if(!image.complete || image.naturalWidth===0) problems.push('broken image');
            return problems;
        })()`);
        if(problems.length)throw new Error(name+' '+width+': '+problems.join(', '));
        if(width===390 || width===1440) {
            const shot=await call('Page.captureScreenshot',{format:'png',captureBeyondViewport:true});
            await writeFile(`${screenshotDir}/${name}-${width}.png`,Buffer.from(shot.data,'base64'));
        }
    }
}
// Real forms and personal assignments are the oracle, never injected graph fixtures.
async function reviewGiftGraphMatrix() {
    if (!await evaluate(`fetch('/health/ready').then(res => res.ok && res.headers.get('X-Santa-Backend') === 'go')`)) {
        throw new Error('Gift graph matrix requires the Go server with PostgreSQL and native engine');
    }
    const extended = process.env.SANTA_GIFT_GRAPH_EXTENDED === '1';
    const widths = extended ? [360, 1440] : [390, 1440];
    const counts = extended ? [2, 12, 25] : [4, 5];
    for (const width of widths) for (const count of counts) for (const restricted of [false, true]) {
        if (extended && restricted !== (count > 2)) continue;
        const label = `graph-${width}-${count}-${restricted ? 'restricted' : 'free'}`;
        await call('Emulation.setDeviceMetricsOverride', {width, height: 900, deviceScaleFactor: 1, mobile: width < 600});
        await navigate('/');
        if (await evaluate(`!!document.querySelector('form[action="/account/logout"]')`)) {
            await form('/account/logout', {}, 'Создать аккаунт');
        }
        const suffix = randomUUID().slice(0, 8);
        const emails = Array.from({length: count}, (_, i) => `matrix-${suffix}-${i}@example.test`);
        const names = emails.map((_, i) => extended && i === 0 ? 'Д'.repeat(46) + suffix : `Участник ${i} ${suffix}`);
        const password = 'Browser-Gift-Password42!';
        for (let i = 0; i < count; i++) {
            await navigate('/register');
            await form('/account/register', {email: emails[i], displayName: names[i], password}, 'Новая игра');
            if (i < count - 1) await form('/account/logout', {}, 'Создать аккаунт');
        }
        const owner = count - 1;
        await form('/actions/create', {title: label}, 'Участники и исключения');
        const path = new URL(await evaluate('location.href')).pathname;
        const actions = path.replace('/games/', '/actions/');
        const exclusions = restricted ? [[0, 1], [1, 2]] : [];
        await form(actions + '/configure', {
            emails: emails.join('\n'),
            exclusions: exclusions.map(([a, b]) => emails[a] + ', ' + emails[b]).join('\n'),
        }, 'Участники и исключения');
        await navigate(path);
        const saved = await evaluate(`({emails: document.querySelector('[name="emails"]').value, exclusions: document.querySelector('[name="exclusions"]').value})`);
        const lines = text => text.split('\n').map(line => line.trim()).filter(Boolean).sort();
        const pairs = text => lines(text).map(line => line.split(',').map(email => email.trim()).sort().join(',')).sort();
        if (JSON.stringify(lines(saved.emails)) !== JSON.stringify([...emails].sort()) ||
            JSON.stringify(pairs(saved.exclusions)) !== JSON.stringify(exclusions.map(([a, b]) => [emails[a], emails[b]].sort().join(',')).sort())) {
            throw new Error(label + ': saved configuration differs from requested participants or exclusions');
        }
        await form(actions + '/publish', {}, 'Ваш подопечный');
        const expected = [];
        // Read every participant's private result through their own authenticated UI.
        for (const i of [owner, ...Array.from({length: owner}, (_, j) => j)]) {
            if (i !== owner) {
                await form('/account/logout', {}, 'Создать аккаунт');
                await navigate('/login');
                await form('/account/login', {email: emails[i], password}, 'Новая игра');
                await navigate(path);
            }
            if (await evaluate(`!!document.querySelector('.gift-graph')`)) throw new Error(label + ': graph before close');
            const recipient = await evaluate(`document.querySelector('.recipient-email')?.textContent.trim()`);
            const to = emails.indexOf(recipient);
            if (to < 0 || to === i || exclusions.some(([a, b]) => (a === i && b === to) || (b === i && a === to))) {
                throw new Error(label + ': invalid private assignment for ' + i);
            }
            expected.push([names[i], names[to]]);
        }
        if (new Set(expected.map(pair => pair[1])).size !== count) throw new Error(label + ': not a bijection');
        await form('/account/logout', {}, 'Создать аккаунт');
        await navigate('/login');
        await form('/account/login', {email: emails[owner], password}, 'Новая игра');
        await navigate(path);
        await form(actions + '/close', {visibility: 'participants'}, 'Схема подарков');
        const sorted = pairs => pairs.map(pair => JSON.stringify(pair)).sort();
        async function assertResult() {
            await until(() => evaluate(`document.querySelectorAll('.gift-cycle path[data-from]').length === ${count}`));
            const result = await evaluate(`(() => {
                const entries = [...document.querySelectorAll('[data-gift-cycle] li')];
                const labels = new Map(entries.map(li => [li.querySelector('[data-giver]').dataset.giver, li.querySelector('[data-giver]').textContent]));
                return {
                    list: entries.map(li => [li.querySelector('[data-giver]').textContent, li.querySelector('[data-recipient]').textContent]),
                    arrows: [...document.querySelectorAll('.gift-cycle path[data-from]')].map(edge => [labels.get(edge.dataset.from), labels.get(edge.dataset.to)]),
                    nodes: [...document.querySelectorAll('.gift-cycle [data-node]')].map(node => [labels.get(node.dataset.node), node.textContent]),
                    geometry: [...document.querySelectorAll('.gift-cycle path[data-from]')].every(edge => {
                        if (edge.getTotalLength() <= 0) return false;
                        const nearest = distance => {
                            const point = edge.getPointAtLength(distance);
                            const screen = new DOMPoint(point.x, point.y).matrixTransform(edge.getScreenCTM());
                            return [...document.querySelectorAll('[data-node]')].map(node => {
                                const rect = node.getBoundingClientRect();
                                const dx = Math.max(rect.left - screen.x, 0, screen.x - rect.right);
                                const dy = Math.max(rect.top - screen.y, 0, screen.y - rect.bottom);
                                return {id: node.dataset.node, distance: dx * dx + dy * dy};
                            }).sort((a, b) => a.distance - b.distance)[0]?.id;
                        };
                        return nearest(0) === edge.dataset.from && nearest(edge.getTotalLength()) === edge.dataset.to;
                    }),
                    painted: [...document.querySelectorAll('.gift-cycle path[data-from]')].every(edge => edge.getTotalLength() > 0 && getComputedStyle(edge).stroke !== 'none' && getComputedStyle(edge).visibility === 'visible' && Number(getComputedStyle(edge).opacity) > 0),
                    visible: getComputedStyle(document.querySelector('.gift-graph-window')).visibility === 'visible' && !document.querySelector('.gift-graph-window').hidden && [...document.querySelectorAll('.gift-node')].every(node => node.getBoundingClientRect().width > 0 && node.scrollHeight <= node.clientHeight && node.scrollWidth <= node.clientWidth),
                    overflow: document.documentElement.scrollWidth > innerWidth,
                    markers: [...document.querySelectorAll('.gift-cycle path[data-from]')].every(edge => getComputedStyle(edge).markerEnd !== 'none'),
                };
            })()`);
            if (JSON.stringify(sorted(result.list)) !== JSON.stringify(sorted(expected)) ||
                JSON.stringify(sorted(result.arrows)) !== JSON.stringify(sorted(expected)) ||
                result.nodes.length !== count || result.nodes.some(([name, text]) => !name || name !== text) ||
                !result.geometry || !result.painted || !result.visible || result.overflow || !result.markers) throw new Error(label + ': results differ from personal assignments or do not fit viewport');
        }
        await assertResult();
        await navigate(path); // Re-read persisted snapshot, rather than only the close response.
        await assertResult();
        const shot = await call('Page.captureScreenshot', {format: 'png', captureBeyondViewport: true});
        await writeFile(`${screenshotDir}/${label}.png`, Buffer.from(shot.data, 'base64'));
        // Shared visibility must also work for a different participant after a new login.
        await form('/account/logout', {}, 'Создать аккаунт');
        await navigate('/login');
        await form('/account/login', {email: emails[0], password}, 'Новая игра');
        await navigate(path);
        await assertResult();
        console.log('PASS: ' + label + ' create/configure/native draw/private assignments/close/persisted graph/participant');
    }
}

async function reviewGiftGraph() {
    const suffix = randomUUID().slice(0, 8);
    const emails = Array.from({length: 5}, (_, i) => `gift-${suffix}-${i}@example.test`);
    const names = ['Александра Мирославовна Северцева', 'Миша', 'Вера Леднёва', 'Миша', 'Лида Полярная'];
    for (let i = 0; i < emails.length; i++) {
        await navigate('/register');
        await form('/account/register', {
            email: emails[i], displayName: names[i], password: 'Browser-Gift-Password42!',
        }, 'Новая игра');
        if (i < emails.length - 1) await form('/account/logout', {}, 'Создать аккаунт');
    }

    await form('/actions/create', {title: 'Подарки под ёлкой'}, 'Участники и исключения');
    const gamePath = new URL(await evaluate('location.href')).pathname;
    const actions = gamePath.replace('/games/', '/actions/');
    // Prohibit every connection between the groups to produce a triple and a pair.
    const exclusions = emails.slice(0, 3).flatMap(a => emails.slice(3).map(b => a + ', ' + b));
    await form(actions + '/configure', {emails: emails.join('\n'), exclusions: exclusions.join('\n')}, 'Участники и исключения');
    await form(actions + '/publish', {}, 'Ваш подопечный');
    if (!await evaluate(`document.querySelector('[name="visibility"]:checked')?.value === 'owner' &&
        !document.querySelector('.gift-graph')`)) throw new Error('Invalid default visibility or graph before close');
    await form(actions + '/close', {visibility: 'participants'}, 'Схема подарков');
    await until(() => evaluate('document.querySelectorAll(".gift-cycle").length === 2'));

    const problems = await evaluate(`(() => {
        const routes = [...document.querySelectorAll('.gift-cycle path[data-from]')];
        const lists = [...document.querySelectorAll('[data-gift-cycle]')];
        const transfers = [...document.querySelectorAll('[data-gift-cycle] li')].map(li =>
            [li.querySelector('[data-giver]').dataset.giver, li.querySelector('[data-recipient]').dataset.recipient]);
        const errors = [];
        if (lists.map(x => x.children.length).sort().join() !== '2,3') errors.push('cycle sizes');
        if (routes.length !== transfers.length || transfers.some(([from, to]) =>
            !routes.some(route => route.dataset.from === from && route.dataset.to === to &&
                getComputedStyle(route).markerEnd !== 'none'))) errors.push('edge direction');
        if (new Set([...document.querySelectorAll('.gift-node')].map(x => x.textContent)).size !== 5) errors.push('duplicate labels');
        if (document.documentElement.outerHTML.includes('@example.test')) errors.push('email in closed HTML');
        return errors;
    })()`);
    if (problems.length) throw new Error('Gift graph: ' + problems.join(', '));

    for (const width of [360, 390, 768, 1440]) {
        await call('Emulation.setDeviceMetricsOverride', {width, height: 900, deviceScaleFactor: 1, mobile: width < 600});
        if (!await evaluate(`document.documentElement.scrollWidth <= innerWidth &&
            [...document.querySelectorAll('.gift-node')].every(node => node.scrollHeight <= node.clientHeight &&
                node.scrollWidth <= node.clientWidth)`)) throw new Error('Gift graph overflow at ' + width);
        const shot = await call('Page.captureScreenshot', {format: 'png', captureBeyondViewport: true});
        await writeFile(`${screenshotDir}/gift-graph-${width}.png`, Buffer.from(shot.data, 'base64'));
    }

    const key = async (key, windowsVirtualKeyCode, text) => {
        await call('Input.dispatchKeyEvent', {type: 'keyDown', key, windowsVirtualKeyCode, text});
        await call('Input.dispatchKeyEvent', {type: 'keyUp', key, windowsVirtualKeyCode});
    };
    await call('Emulation.setDeviceMetricsOverride', {width: 390, height: 900, deviceScaleFactor: 1, mobile: true});
    await evaluate(`document.querySelector('[data-zoom="1"]').focus()`);
    await key('Enter', 13, '\r');
    if (!await evaluate(`document.querySelector('[data-zoom="0"]').textContent === '125%'`)) throw new Error('Keyboard zoom failed');
    await key('Tab', 9);
    if (!await evaluate('document.activeElement.matches(".gift-graph-window")')) throw new Error('Cannot tab to the gift graph');
    await key('ArrowRight', 39);
    await until(() => evaluate('document.activeElement.scrollLeft > 0'));
    if (!await evaluate('document.documentElement.scrollWidth <= innerWidth')) throw new Error('Zoom overflow outside viewport');

    await call('Emulation.setScriptExecutionDisabled', {value: true});
    await call('Page.reload');
    await until(() => evaluate('document.querySelector(".gift-graph-window")?.hidden === true && document.readyState === "complete"'));
    await evaluate('document.querySelector(".gift-graph-list summary").focus()');
    await key('Enter', 13, '\r');
    if (!await evaluate('document.querySelector(".gift-graph-list").open && document.querySelectorAll("[data-giver]").length === 5')) {
        throw new Error('Keyboard list without JavaScript failed');
    }
    await call('Emulation.setScriptExecutionDisabled', {value: false});

    await call('Network.enable');
    await call('Network.setBlockedURLs', {urls: ['*/static/vendor/svg-3.2.6.min.js']});
    try {
        await call('Page.reload', {ignoreCache: true});
        await until(() => evaluate(`document.readyState === 'complete' &&
            typeof window.SVG === 'undefined' && document.querySelector('.gift-graph-window').hidden &&
            document.querySelector('.gift-graph-list').open && document.querySelectorAll('[data-giver]').length === 5`));
    } finally {
        await call('Network.setBlockedURLs', {urls: []});
    }
    console.log('PASS: closed game gift graph at 360/390/768/1440, directions, labels, keyboard, and list with JavaScript or SVG.js unavailable');
}

try {
if (process.env.SANTA_GIFT_GRAPH_ONLY !== '1') {
const suffix=randomUUID().slice(0,8);
const emails=[`browser-${suffix}-a@example.test`,`browser-${suffix}-b@example.test`];
const password='Browser-Gift-Password42!';
await call('Page.enable');
await navigate('/');
await call('Page.bringToFront');
await evaluate(`document.querySelector('.skip-link').focus()`);
await call('Input.dispatchKeyEvent',{type:'keyDown',key:'Tab',code:'Tab',windowsVirtualKeyCode:9});
await call('Input.dispatchKeyEvent',{type:'keyUp',key:'Tab',code:'Tab',windowsVirtualKeyCode:9});
if(!await evaluate(`document.activeElement.matches('.brand') && getComputedStyle(document.activeElement).outlineStyle !== 'none'`))throw new Error('Keyboard focus is not visible');
for(let i=0;i<2;i++) {
    await navigate('/register');
    if(i===0)await reviewPage('register');
    await form('/account/register',{email:emails[i],displayName:`Browser Guest ${i}`,password},'Новая игра');
    if(i===0) { await reviewPage('empty-games'); await form('/account/logout',{},'Создать аккаунт'); await reviewPage('home'); }
}
await form('/actions/create',{title:'Browser game'},'Участники и исключения');
const gamePath=new URL(await evaluate('location.href')).pathname;
const gameId=gamePath.split('/').at(-1);
await reviewPage('draft');
if(!await evaluate(`document.querySelector('form[action$="/publish"] button').disabled`))throw new Error('Draw must be disabled for empty roster');
await form(`/actions/${gameId}/configure`,{emails:emails.join('\n'),exclusions:''},'Участники и исключения');
if(await evaluate(`document.querySelector('form[action$="/publish"] button').disabled`))throw new Error('Draw must be enabled after saving a valid roster');
await form(`/actions/${gameId}/publish`,{},'Ваш подопечный');
await reviewPage('recipient');
let body=await evaluate('document.body.innerText');
if(!body.includes(emails[0])||body.includes(emails[1]))throw new Error('Recipient privacy violation');
await call('Emulation.setDeviceMetricsOverride',{width:390,height:844,deviceScaleFactor:1,mobile:true});
if(await evaluate('document.documentElement.scrollWidth > innerWidth'))throw new Error('Mobile horizontal overflow');
const shot=await call('Page.captureScreenshot',{format:'png',captureBeyondViewport:true});
await writeFile('/tmp/santa-game-mobile.png',Buffer.from(shot.data,'base64'));
await form('/account/logout',{},'Создать аккаунт');
await navigate('/login');await reviewPage('login');
await form('/account/login',{email:emails[0],password},'Новая игра');
await navigate(gamePath);await until(()=>evaluate(`document.body.innerText.includes('Ваш подопечный')`));
body=await evaluate('document.body.innerText');
if(!body.includes(emails[1])||body.includes(emails[0]))throw new Error('Second recipient privacy violation');
await call('Emulation.setDeviceMetricsOverride',{width:1280,height:900,deviceScaleFactor:1,mobile:false});
await navigate('/login?error=login_failed');await reviewPage('login-error');
await navigate('/not-found');await reviewPage('not-found');
await navigate('/Error');await reviewPage('error');
console.log('PASS: responsive pages at 360/390/768/1440, labels, images, disabled draw, screenshots;  real browser forms, registration/login/logout, saved roster, draw, two private recipients, mobile width');
}
await call('Page.enable');
await navigate('/');
const isGo = await evaluate(`fetch('/health/ready').then(res => res.headers.get('X-Santa-Backend') === 'go')`);
if (isGo || process.env.SANTA_GIFT_GRAPH_ONLY === '1') await reviewGiftGraphMatrix();
if (isGo) {
    if (await evaluate(`!!document.querySelector('form[action="/account/logout"]')`)) {
        await form('/account/logout', {}, 'Создать аккаунт');
    }
    await reviewGiftGraph();
}
} finally {
    ws.close();
    await fetch(cdp + '/json/close/' + tab.id);
}
