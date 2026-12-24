import type { Layout } from '../model/layout';
import { useViewSettings, type Place } from '../state/viewSettings';
import { Segments } from '../ui';

export function LayoutSwitch({ place }: { place: Place }) {
  const view = useViewSettings();
  return (
    <Segments<Layout> label="Layout" value={view.layouts[place]} onChange={(l) => view.setLayout(place, l)}
      options={[{ value: 'list', label: 'List', icon: 'list' }, { value: 'tiles', label: 'Tiles', icon: 'tiles' }, { value: 'gallery', label: 'Gallery', icon: 'grid' }]} />
  );
}
