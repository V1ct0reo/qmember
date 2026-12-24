import type { Print } from '../../api';
import { addItems, EMPTY_SHEET, FIRST_LOOK, isOnSheet, latestPrints, memoryTarget, pagesOf, removeItem, restoreItem, roomText, setLook, setWords, TEMPLATES } from '../sheet';

const item = (id: string) => ({ target: memoryTarget(id) });
const some = (n: number) => Array.from({ length: n }, (_, i) => item(`M${i}`));

test('the first label brings a look along, and it is not the plain one', () => {
  const { sheet, added } = addItems(EMPTY_SHEET, [item('A')]);
  expect(added).toEqual([memoryTarget('A')]);
  expect(sheet.look).toEqual(FIRST_LOOK);
  expect(FIRST_LOOK.template).not.toBe('plain');
});
test('a label already on it is not added twice, but learns its album on the shelf', () => {
  const first = setWords(addItems(EMPTY_SHEET, [item('A')]).sheet, memoryTarget('A'), { line: 'mine' });
  const { sheet, added } = addItems(first, [{ ...item('A'), shelf_id: 'S1' }, item('B')]);
  expect(added).toEqual([memoryTarget('B')]);
  expect(sheet.items[0]).toEqual({ target: memoryTarget('A'), line: 'mine', shelf_id: 'S1' });
});
test('one look for the whole sheet, remembered for the next one', () => {
  const s = setLook(addItems(EMPTY_SHEET, some(3)).sheet, TEMPLATES[1].look);
  const empty = s.items.reduce((acc, i) => removeItem(acc, i.target), s);
  expect(empty.look).toBeNull();
  expect(addItems(empty, [item('Z')]).sheet.look).toEqual(TEMPLATES[1].look);
});
test('undo puts a label back where it was', () => {
  const s = addItems(EMPTY_SHEET, some(3)).sheet;
  const off = removeItem(s, memoryTarget('M1'));
  expect(isOnSheet(off, memoryTarget('M1'))).toBe(false);
  expect(restoreItem(off, s.items[1], 1)).toEqual(s);
});
test('room and pages', () => {
  expect(roomText(addItems(EMPTY_SHEET, some(5)).sheet)).toBe('room for 7 more');
  expect(roomText(addItems(EMPTY_SHEET, some(12)).sheet)).toMatch(/^full/);
  expect(pagesOf(addItems(EMPTY_SHEET, some(13)).sheet)).toBe(2);
});
test('a memory shows its newest print', () => {
  const print = (id: string, ids: string[]) => ({ id, items: ids.map((x) => ({ target: { ...memoryTarget(x), slug: '' } })) }) as unknown as Print;
  const m = latestPrints([print('new', ['A']), print('old', ['A', 'B'])]);
  expect([m.get('memory:A')?.print.id, m.get('memory:B')?.print.id, m.get('memory:C')]).toEqual(['new', 'old', undefined]);
});
