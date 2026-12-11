(() => {
    const graph = document.querySelector('.gift-graph');
    if (!graph) return;

    const svg = window.SVG;
    const fallback = graph.querySelector('.gift-graph-list');
    if (!svg) {
        fallback.open = true;
        return;
    }

    const viewport = graph.querySelector('.gift-graph-window');
    const sheet = graph.querySelector('.gift-graph-sheet');
    const tools = graph.querySelector('.gift-graph-tools');

    function layout(count, height) {
        const half = height / 2;
        const row = height + 48;
        if (count === 2) return [[140, 14 + half], [140, 14 + half + row]];
        if (count === 3) return [[140, 12 + half], [215, 12 + half + row], [65, 12 + half + row]];

        // Follow the right column down, then the left column back up.
        const right = Math.ceil(count / 2);
        const left = count - right;
        return Array.from({length: count}, (_, i) => {
            const step = i < right ? i : (count - 1 - i) * (right - 1) / (left - 1);
            return [i < right ? 215 : 65, 12 + half + step * row];
        });
    }

    function edge(start, end, width, height, margin) {
        const dx = end[0] - start[0];
        const dy = end[1] - start[1];
        const t = Math.min((width / 2 + margin) / Math.abs(dx), (height / 2 + margin) / Math.abs(dy));
        return [start[0] + dx * t, start[1] + dy * t];
    }

    function drawCycle(list) {
        const givers = [...list.querySelectorAll('[data-giver]')];
        const count = givers.length;
        if (count < 2) return;
        const pair = count === 2;
        const color = pair ? '#822f38' : '#214b3c';
        const figure = document.createElement('figure');
        figure.className = pair ? 'gift-cycle gift-cycle-pair' : 'gift-cycle';
        const title = document.createElement('figcaption');
        title.textContent = pair ? 'Взаимная пара' : count === 3 ? 'Цикл из трёх участников' : 'Цикл · ' + count;
        figure.append(title);
        sheet.append(figure);

        const drawing = svg.SVG().addTo(figure).viewbox(0, 0, 280, 180).attr('focusable', 'false');
        const routes = drawing.group();
        const marker = drawing.marker(10, 10, add => add.path('M0 0L10 5L0 10Z').fill(color))
            .ref(10, 5).orient('auto').attr('markerUnits', 'userSpaceOnUse');

        const width = pair ? 142 : 116;
        const cards = givers.map(giver => {
            const card = document.createElement('div');
            card.className = 'gift-node';
            card.textContent = giver.textContent;
            const object = drawing.foreignObject(width, 1).attr('data-node', giver.dataset.giver);
            object.node.append(card);
            return {card, object};
        });
        const height = cards.reduce((max, {card}) => Math.max(max, card.offsetHeight), 0);
        const points = layout(count, height);

        cards.forEach(({card, object}, i) => {
            const [x, y] = points[i];
            card.style.height = height + 'px';
            object.height(height + 3).move(x - width / 2, y - height / 2);

            const next = (i + 1) % count;
            let path;
            if (pair) {
                const sign = i === 0 ? 1 : -1;
                const start = y + sign * (height / 2 + 4);
                const end = points[next][1] - sign * (height / 2 + 4);
                const side = x + sign * 22;
                const bend = x + sign * 56;
                path = `M${side} ${start} C${bend} ${start + sign * 10} ${bend} ${end - sign * 10} ${side} ${end}`;
            } else {
                const start = edge(points[i], points[next], width, height, 4);
                const end = edge(points[next], points[i], width, height, 4);
                path = `M${start.join(' ')} L${end.join(' ')}`;
            }
            routes.path(path).fill('none').stroke({color, width: 2})
                .marker('end', marker).attr({'data-from': givers[i].dataset.giver, 'data-to': givers[next].dataset.giver});
        });
        drawing.viewbox(0, 0, 280, points.reduce((bottom, [, y]) => Math.max(bottom, y), 0) + height / 2 + 14);
    }

    document.fonts.ready.then(() => {
        viewport.hidden = false;
        graph.querySelectorAll('[data-gift-cycle]').forEach(drawCycle);
        tools.hidden = false;
    }).catch(() => {
        viewport.hidden = true;
        fallback.open = true;
    });

    let zoom = 100;
    const reset = tools.querySelector('[data-zoom="0"]');
    tools.addEventListener('click', event => {
        const button = event.target.closest('button');
        if (!button) return;
        const step = Number(button.dataset.zoom);
        zoom = step ? Math.min(200, Math.max(100, zoom + step * 25)) : 100;
        sheet.style.setProperty('--graph-width', zoom + '%');
        sheet.style.setProperty('--graph-zoom', zoom / 100);
        reset.textContent = zoom + '%';
        reset.setAttribute('aria-label', 'Сбросить масштаб (сейчас ' + zoom + '%)');
    });
})();
