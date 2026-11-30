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
    const scrolled = [];
    ids.forEach((list, i) => list.forEach(id => {
        if (!(id in byId)) {
            byId[id] = {
                id,
                closest: sel => (sel === '.slidelang-slide' ? slides[i] : null),
                scrollIntoView() { scrolled.push(id); },
            };
        }
    }));
    ctx.document.getElementById = id => byId[id] || null;
    const nav = vm.runInContext('SlideNavigation', ctx);
    nav.slides = slides;
    nav.totalSlides = slides.length;
    nav.currentSlide = 0;
    const visited = [];
    nav.goToSlide = index => { visited.push(index); nav.currentSlide = index; };
    return { nav, visited, scrolled };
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

test('a link to an id on another slide goes to that slide and scrolls it to the target', () => {
    const { nav, visited, scrolled } = deck([['heading-intro'], ['eq-einstein'], ['fig-logo', 'tab-datos']]);
    for (const [href, slide] of [['#eq-einstein', 1], ['#fig-logo', 2], ['#tab-datos', 2]]) {
        nav.currentSlide = 0;
        const ev = click(href);
        nav.handleAnchorClick(ev);
        assert.equal(ev.defaultPrevented, true, href);
        assert.equal(visited.at(-1), slide, href);
        assert.equal(scrolled.at(-1), href.slice(1), href);
    }
});

test('a link whose slide change does not happen (a transition in progress) does not scroll', () => {
    const { nav, scrolled } = deck([[], ['eq-a']]);
    nav.goToSlide = () => {};
    const ev = click('#eq-a');
    nav.handleAnchorClick(ev);
    assert.equal(ev.defaultPrevented, true);
    assert.deepEqual(scrolled, []);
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
