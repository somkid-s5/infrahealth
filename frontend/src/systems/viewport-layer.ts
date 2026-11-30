// Keep fixed layers outside scrolling containers, which establish their own
// containing block when container queries are enabled.
export function viewportLayer(node: HTMLElement) {
  document.body.appendChild(node);
  return { destroy() { node.remove(); } };
}
