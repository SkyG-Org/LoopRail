// markup is the one place a string of HTML a script built crosses into the
// page. The lint of the HTML sinks (lint/html-sinks.grit) leaves this file
// out, and no other: every other script writes innerHTML, outerHTML or
// insertAdjacentHTML only with static markup, and a string it built only
// through these two. Each script that calls them, and why what it passes is
// escaped, is a row of lint/README.md, which render/tslint_test.go holds to
// the calls in the sources. The helpers escape nothing themselves: what
// they are given is already escaped, or is HTML a server rendered, or what
// markdown-it rendered.
//
//   put(el, html)         Sets el's content to html.
//   add(el, where, html)  Inserts html at where of el, as
//                         insertAdjacentHTML does.
namespace looprail.markup {
  export function put(el: Element, html: string): void {
    el.innerHTML = html;
  }

  export function add(el: Element, where: InsertPosition, html: string): void {
    el.insertAdjacentHTML(where, html);
  }
}
