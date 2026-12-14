import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { expect, it, vi } from 'vitest';
import { ReadOnlyBoard } from './ReadOnlyBoard';

it('keeps recorded text accessible while blocking controls added by later replay events', async () => {
  const command = vi.fn();
  const {rerender} = render(<ReadOnlyBoard><button onClick={command}>SAS123</button></ReadOnlyBoard>);
  expect(screen.getByRole('region', {name: 'Recorded strip board, read only'})).not.toHaveAttribute('inert');
  expect(screen.getByRole('button', {name: 'SAS123'})).toBeDisabled();
  rerender(<ReadOnlyBoard><button onClick={command}>SAS123</button><button onClick={command}>New strip</button></ReadOnlyBoard>);
  await waitFor(() => expect(screen.getByRole('button', {name: 'New strip'})).toBeDisabled());
  fireEvent.click(screen.getByRole('button', {name: 'New strip'}));
  fireEvent.keyDown(screen.getByRole('button', {name: 'SAS123'}), {key: 'Enter'});
  expect(command).not.toHaveBeenCalled();
});
