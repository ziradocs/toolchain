// Copyright 2026 Misael Monterroca
// SPDX-License-Identifier: Apache-2.0

'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const vm = require('node:vm');
const { loadModule } = require('./harness.js');

// deck arma SlideNavigation sobre láminas falsas: ids[i] son los ids de los
// elementos de la lámina i. getElementById devuelve el primero con ese id,
// como el navegador, y closest('.slidelang-slide') su lámina.
function deck(ids) {
    const ctx = loadModule('navigation.js');
    const slides = ids.map((_, i) => ({ id: 'slidelang-slide-' + i }));
    const byId = {};
    ids.forEach((list, i) => list.forEach(id => {
        if (!(id in byId)) {
            byId[id] = { closest: sel => (sel === '.slidelang-slide' ? slides[i] : null) };
        }
    }));
    ctx.document.getElementById = id => byId[id] || null;
    const nav = vm.runInContext('SlideNavigation', ctx);
    nav.slides = slides;
    nav.totalSlides = slides.length;
    nav.currentSlide = 0;
    const visited = [];
    nav.goToSlide = index => { visited.push(index); };
    return { nav, visited };
}

// click es el evento de un clic simple en un <a href>.
function click(href, extra = {}) {
    const link = { getAttribute: name => (name === 'href' ? href : null) };
    const ev = {
        button: 0,
        defaultPrevented: false,
        target: { closest: sel => (sel === 'a[href^="#"]' && href.startsWith('#') ? link : null) },
        preventDefault() { this.defaultPrevented = true; },
        ...extra,
    };
    return ev;
}

test('a link to an id on another slide goes to that slide', () => {
    const { nav, visited } = deck([['heading-intro'], ['eq-einstein'], ['fig-logo', 'tab-datos']]);
    for (const [href, slide] of [['#eq-einstein', 1], ['#fig-logo', 2], ['#tab-datos', 2]]) {
        const ev = click(href);
        nav.handleAnchorClick(ev);
        assert.equal(ev.defaultPrevented, true, href);
        assert.equal(visited.at(-1), slide, href);
    }
});

test('a link reaches the first element with that id, like the browser', () => {
    const { nav, visited } = deck([[], ['fig-a'], ['fig-a']]);
    nav.handleAnchorClick(click('#fig-a'));
    assert.deepEqual(visited, [1]);
});

test('a percent-encoded fragment is decoded before looking it up', () => {
    const { nav, visited } = deck([[], ['heading-sección']]);
    nav.handleAnchorClick(click('#heading-secci%C3%B3n'));
    assert.deepEqual(visited, [1]);
});

test('a link on the current slide, to no id, or with a modifier is left to the browser', () => {
    const { nav, visited } = deck([['heading-intro'], ['eq-a']]);
    for (const ev of [
        click('#heading-intro'),
        click('#nada'),
        click('#'),
        click('#%E0%A4%A'),
        click('#eq-a', { ctrlKey: true }),
        click('#eq-a', { button: 1 }),
        click('#eq-a', { defaultPrevented: true }),
        click('https://example.com/#eq-a'),
    ]) {
        const already = ev.defaultPrevented;
        nav.handleAnchorClick(ev);
        assert.equal(ev.defaultPrevented, already);
    }
    assert.deepEqual(visited, []);
});
