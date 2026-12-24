import { knownNames, often, search, similar, suggest } from '../find';
import { mem, year } from './memories';

const names = { albums: new Map([['G1', 'Summers at the lake']]), members: new Map([['anna', 'Anna']]) };
const song = mem({ kind: 'audio', title: 'Grandma sings the harbour song', people: ['Grandma Elsa'], tags: ['singing'] });
const canoe = year(1987, { title: 'The green canoe', people: ['Ruth', 'Paul'], tags: ['lake', 'boat'], groups: ['G1'] });
const jetty = year(1988, { title: 'The jetty', people: ['Ruth'], tags: ['lake'], uploaded_by: 'anna' });
const all = [song, canoe, jetty];
const find = (q: string) => search(q, all, names).map((m) => m.title);

test('filler words are dropped, a kind word filters, beginnings of words match', () => {
  expect(find('that recording of Grandma sing')).toEqual([song.title]);
  expect(find('singing')).toEqual([song.title]);
  expect(find('recording')).toEqual([song.title]);
  expect(find('photo grandma')).toEqual([]);
});
test('dates, decades, albums, tags and who added it are searched', () => {
  expect(find('1987')).toEqual([canoe.title]);
  expect(find('1980s')).toEqual([canoe.title, jetty.title]);
  expect(find('summers')).toEqual([canoe.title]);
  expect(find('anna')).toEqual([jetty.title]);
});
test('accents don’t matter, and an empty search finds nothing', () => {
  expect(search('rene', [mem({ people: ['René'] })], names)).toHaveLength(1);
  expect(find('  the ')).toEqual([]);
});
test('suggestions: people before tags, beginnings of any word, not those chosen already', () => {
  const known = knownNames(all);
  expect(suggest('el', known, new Set()).map((k) => k.name)).toEqual(['Grandma Elsa']);
  expect(suggest('ruth', known, new Set(['person:Ruth']))).toEqual([]);
  expect(suggest('', known, new Set())).toEqual([]);
  expect(often(new Set(['person:Paul']), all, known).map((k) => k.name)).toEqual(expect.arrayContaining(['Ruth', 'lake', 'boat']));
});
test('similar memories say why, and never include a removed one', () => {
  const gone = year(1987, { link_state: { state: 'removed', changed_at: '' } });
  const s = similar(canoe, [...all, gone]);
  expect(s.map((x) => x.memory.id)).toEqual([jetty.id]);
  expect(s[0].why).toBe('1988');
});
