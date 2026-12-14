// values says whether a value is a secret by its name, which the pages
// hide until a person reveals it, and what a hidden value shows; and how
// often a state entry changed, in words. It holds no DOM. A value in
// words, its line, is looprail.json's (json.ts), the one value component
// of the pages. render.SecretName and render.Mask are the server's twins,
// and TestDetailsFollowTheSharedRules in web/simple holds the two to the same
// pattern and cases.
namespace looprail.values {
  // secretName is what a secret's name holds, in any case. The rule goes by
  // the name alone: a value is never read to guess.
  export const secretName = /token|secret|password|key/i;

  // mask is what a hidden value shows.
  export const mask = '••••';

  // secret says the input or entry named name holds a secret.
  export function secret(name: string): boolean {
    return secretName.test(name);
  }

  // changes is how often an entry changed and the step that changed it
  // last, as the State view says it: "2 changes · last set by build", or
  // "last appended by" for a change that added to a list.
  export function changes(n: number, last?: { step: string; op: string } | null): string {
    const count = n === 1 ? '1 change' : n + ' changes';
    if (!last || !last.step) return count;
    return count + ' · last ' + (last.op === 'append' ? 'appended' : 'set') + ' by ' + last.step;
  }
}
