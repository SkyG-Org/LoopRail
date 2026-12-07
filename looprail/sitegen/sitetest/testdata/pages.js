// pages.js checks a page of the built site in a headless browser, after
// guard.js, and marks the body data-test="passed" when every check holds.
// The query says what the tab emulates: dark (browsertest.Dark), reduced
// (browsertest.ReducedMotion) and phone (the page sits in a 375 px frame,
// as a headless window is never narrower than 500 px). The page is the
// site's root's file the path names, as sitetest.Pages names it.
(function () {
    'use strict';
    var query = new URLSearchParams(location.search),
        dark = query.has('dark'),
        reduced = query.has('reduced'),
        phone = query.has('phone'),
        labels = ['Home', 'Docs', 'Cheatsheet', 'Spec'],
        files = ['index.html', 'docs/index.html', 'cheatsheet/index.html', 'guide/index.html'],
        root = location.origin + '/',
        built = window.testBuilt;

    function must(ok, message) {
        if (!ok) throw new Error(message);
    }
    function shown(el) {
        return !!el && el.getClientRects().length > 0 && getComputedStyle(el).visibility !== 'hidden';
    }
    // colourOf is what CSS makes of value as a background, here.
    function colourOf(value) {
        var probe = document.createElement('span');
        probe.style.background = value;
        document.body.appendChild(probe);
        var c = getComputedStyle(probe).backgroundColor;
        probe.remove();
        return c;
    }

    function checkNav(where) {
        var nav = document.querySelector(where + ' nav.pages');
        must(nav, 'the ' + where + ' has no nav');
        var links = [].slice.call(nav.querySelectorAll('a'));
        must(links.map(function (a) { return a.textContent.trim(); }).join(' ') === labels.join(' '),
            'the ' + where + "'s nav holds " + links.map(function (a) { return a.textContent.trim(); }).join(', ') + ', want ' + labels.join(', '));
        links.forEach(function (a, i) {
            must(a.href === root + files[i], 'the ' + where + "'s " + labels[i] + ' links ' + a.href + ', want ' + root + files[i]);
            must(shown(a), 'the ' + where + "'s " + labels[i] + ' is not shown');
        });
    }

    function check() {
        must(matchMedia('(prefers-color-scheme: dark)').matches === dark, 'the browser did not apply the colour scheme as asked');
        must(matchMedia('(prefers-reduced-motion: reduce)').matches === reduced, 'the browser did not apply prefers-reduced-motion as asked');
        must(innerWidth === (phone ? 375 : 1280), 'the page is ' + innerWidth + ' px wide');
        var bg = getComputedStyle(document.body).backgroundColor;
        must(bg === colourOf('var(--bg)') && bg === (dark ? 'rgb(31, 22, 17)' : 'rgb(255, 250, 240)'),
            'the page is not on the ' + (dark ? 'dark' : 'light') + ' --bg: ' + bg);

        checkNav('header.top');
        checkNav('footer.foot');

        var brand = /** @type {HTMLAnchorElement} */ (document.querySelector('header.top a.brand'));
        must(brand && brand.textContent.trim() === 'Looprails', 'the brand does not read Looprails');
        must(brand.href === root + files[0], 'the brand links ' + brand.href + ', not Home');
        must(shown(brand), 'the brand is not shown');

        var gh = /** @type {HTMLAnchorElement} */ (document.querySelector('header.top a.github'));
        must(gh && gh.getAttribute('aria-label') === 'GitHub', 'the header has no link named GitHub');
        must(gh.href === 'https://github.com/SkyG-Org/LoopRail', 'the GitHub link goes to ' + gh.href);
        must(shown(gh), 'the GitHub link is not shown');

        var label = document.getElementById('release');
        must(label && label.closest('header.top'), 'the header has no version label');
        must(label.textContent === built.version && label.getAttribute('href') === built.href,
            'the version label shows ' + label.textContent + ' linking ' + label.getAttribute('href') + ', want ' + built.version + ' linking ' + built.href);
        must(shown(label), 'the version label is not shown');

        var rails = getComputedStyle(document.body, '::before'),
            mask = rails.maskImage || rails.webkitMaskImage;
        must(rails.content !== 'none' && rails.display !== 'none' && rails.position === 'fixed' && rails.top === '0px' && rails.bottom === '0px',
            'the rail background does not fill the window: ' + [rails.content, rails.display, rails.position, rails.top, rails.bottom].join(' '));
        must(/^url\("data:image\/svg\+xml/.test(mask), 'the rail background has no tracks: its mask is ' + mask);
        must(rails.backgroundColor === colourOf('var(--rails)') && rails.backgroundColor !== 'rgba(0, 0, 0, 0)',
            'the rails are ' + rails.backgroundColor + ', not --rails');

        var tokens = [].slice.call(document.querySelectorAll('pre [class^="tk-"]'));
        must(tokens.length > 0, 'no code is highlighted');
        must(tokens.some(function (s) { return getComputedStyle(s).color !== getComputedStyle(s.closest('pre')).color; }),
            'the highlighted tokens are all in the code\'s own colour');
        [].forEach.call(document.querySelectorAll('code.language-toml, code.language-sh'), function (code) {
            must(code.querySelector('[class^="tk-"]'), 'a ' + code.className + ' block is not highlighted: ' + code.textContent.slice(0, 80));
        });
        // The page's scripts are in its body; the tests' are in its head.
        [].forEach.call(document.querySelectorAll('body script'), function (s) {
            var m = /function (?:toml|colour)\(|Demo\.colour\(/.exec(s.text);
            must(!m, 'the page holds a tokeniser: ' + (m && m[0]));
        });

        var problems = window.testProblems();
        must(problems.length === 0, problems.join('; '));
    }

    window.addEventListener('load', function () {
        setTimeout(function () {
            try {
                check();
                document.body.dataset.test = 'passed';
            } catch (e) {
                document.body.dataset.failure = e.message;
            }
        }, 1500);
    });
})();
