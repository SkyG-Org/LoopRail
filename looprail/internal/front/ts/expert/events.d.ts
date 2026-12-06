// The events the Expert page's scripts send each other with a detail, which
// addEventListener types as a CustomEvent.

interface LooprailEvents {
  'looprail-answer': CustomEvent;
  'looprail-card-shown': CustomEvent;
  'looprail-note': CustomEvent;
  'looprail-notes': CustomEvent;
  'looprail-panel': CustomEvent;
  'looprail-state-open': CustomEvent;
  'looprail-state-trace': CustomEvent;
  'looprail-trail': CustomEvent;
}
interface DocumentEventMap extends LooprailEvents {}
interface WindowEventMap extends LooprailEvents {}
interface HTMLElementEventMap extends LooprailEvents {}
