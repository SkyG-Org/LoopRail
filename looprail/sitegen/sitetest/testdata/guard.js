// guard.js runs first on every page the browser tests of the built site
// serve, after a Content-Security-Policy that blocks any request to another
// site. It stands in for GitHub: the one request a page may make to another
// site, the latest release, is answered with window.testBuilt, the version
// the site was built with, so the label keeps it. It notes, for
// window.testProblems to return, an error the page throws, rejects or logs,
// a file it cannot load, and a request to another site: a fetch, a request
// the policy blocks, or a file the browser fetched.
(function () {
    'use strict';
    var latest = 'https://api.github.com/repos/SkyG-Org/LoopRail/releases/latest',
        built = window.testBuilt,
        problems = [],
        own = window.fetch.bind(window);
    // A ResizeObserver that deferred a notification to the next frame is
    // reported as an error event but logged to no console: no error here.
    window.addEventListener('error', function (e) {
        if (e.target && e.target !== window) {
            var el = /** @type {any} */ (e.target);
            problems.push('could not load ' + (el.src || el.href || el.tagName));
        } else if (!/^ResizeObserver loop/.test(e.message)) problems.push('threw: ' + e.message);
    }, true);
    window.addEventListener('unhandledrejection', function (e) { problems.push('unhandled rejection: ' + String(e.reason)); });
    ['log', 'info', 'warn', 'error', 'debug'].forEach(function (k) {
        console[k] = function () { problems.push('logged (' + k + '): ' + Array.prototype.join.call(arguments, ' ')); };
    });
    document.addEventListener('securitypolicyviolation', function (e) {
        problems.push('requested ' + e.blockedURI + ' (' + e.violatedDirective + ')');
    });
    window.fetch = function (input, init) {
        var url = new URL(input instanceof Request ? input.url : String(input), location.href);
        if (url.origin === location.origin) return own(input, init);
        if (url.href !== latest) {
            problems.push('fetched ' + url.href);
            return Promise.reject(new TypeError('Failed to fetch'));
        }
        var answer = JSON.stringify({ tag_name: 'looprail-' + built.version, html_url: built.href });
        return Promise.resolve(new Response(answer, { status: 200, headers: { 'Content-Type': 'application/json' } }));
    };
    window.testProblems = function () {
        performance.getEntriesByType('resource').forEach(function (r) {
            if (!/^(data|blob):/.test(r.name) && new URL(r.name).origin !== location.origin) problems.push('fetched ' + r.name);
        });
        return problems.slice();
    };
})();
