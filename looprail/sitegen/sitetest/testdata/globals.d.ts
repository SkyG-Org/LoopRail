// What guard.js and the tests put on window, for the type check of the
// scripts the browser tests run.
interface Window {
    // testBuilt is the version the site was built with, and its release's
    // page, which guard.js answers GitHub's latest release with.
    testBuilt: { version: string; href: string };
    // testProblems returns what guard.js noted the page did wrong.
    testProblems(): string[];
}
