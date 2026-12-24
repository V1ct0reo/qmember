import { memo } from 'react';
import { parse, SvgAst, type JsxAST } from 'react-native-svg';

import { C } from '../theme';
import { ICONS, type IconName } from './iconPaths';

/** Parsed once per icon and colour; an overview shows dozens of the same. */
const cache = new Map<string, JsxAST | null>();

function astOf(name: IconName, colour: string): JsxAST | null {
  const key = `${name} ${colour}`;
  let ast = cache.get(key);
  if (ast === undefined) {
    ast = parse(
      `<svg viewBox="0 0 24 24" fill="none" stroke="${colour}" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">${ICONS[name].replaceAll('currentColor', colour)}</svg>`,
    );
    cache.set(key, ast);
  }
  return ast;
}

export const Icon = memo(function Icon({ name, size = 22, color = C.ink }: { name: IconName; size?: number; color?: string }) {
  return <SvgAst ast={astOf(name, color)} override={{ width: size, height: size }} />;
});
