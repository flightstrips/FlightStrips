import { useLayoutEffect, useRef, type ReactNode, type SyntheticEvent } from 'react';

/** Keep the real board readable and scrollable while disabling its operational controls. */
export function ReadOnlyBoard({children}: {children: ReactNode}) {
  const root = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const element = root.current!;
    const disableControls = () => {
      for (const control of element.querySelectorAll<HTMLElement>('button,input,select,textarea,a[href],[tabindex],[draggable],[contenteditable]')) {
        if (control instanceof HTMLButtonElement || control instanceof HTMLInputElement
          || control instanceof HTMLSelectElement || control instanceof HTMLTextAreaElement) {
          if (!control.disabled) control.disabled = true;
        }
        if (control.tabIndex !== -1) control.tabIndex = -1;
        if (control.getAttribute('aria-disabled') !== 'true') control.setAttribute('aria-disabled', 'true');
        if (control.draggable) control.draggable = false;
        if (control.isContentEditable) control.contentEditable = 'false';
      }
    };
    disableControls();
    const observer = new MutationObserver(disableControls);
    observer.observe(element, {childList: true, subtree: true, attributes: true,
      attributeFilter: ['disabled', 'tabindex', 'href', 'draggable', 'contenteditable']});
    return () => observer.disconnect();
  }, []);
  const block = (event: SyntheticEvent) => { event.preventDefault(); event.stopPropagation(); };
  return <div ref={root} className="playback-board" role="region" tabIndex={0} aria-label="Recorded strip board, read only"
    onClickCapture={block} onDoubleClickCapture={block} onContextMenuCapture={block} onDragStartCapture={block}
    onPointerDownCapture={event => event.stopPropagation()}
    onKeyDownCapture={event => {
      event.stopPropagation();
      if (event.key === 'Enter' || event.key === ' ') event.preventDefault();
    }}>
    {children}
  </div>;
}
