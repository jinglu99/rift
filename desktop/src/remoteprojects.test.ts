import { describe, expect, it } from 'vitest';
import type { Device, Info, Project } from '../../shared/types';
import { projectsToLoad } from './remoteprojects';

const device = (id: string, online = true, local = false): Device =>
  ({ info: { device_id: id } as Info, online, local }) as Device;
const proj = (path: string): Project =>
  ({ path, name: 'p', default_name: true, init_script: '' }) as Project;

describe('projectsToLoad', () => {
  it('asks again for other online devices whose projects never came or came back empty', () => {
    expect(
      projectsToLoad(
        [
          device('me', true, true),
          device('never'),
          device('empty'),
          device('known'),
          device('off', false),
        ],
        { empty: [], known: [proj('/p')], off: [] },
      ),
    ).toEqual(['never', 'empty']);
  });

  it('has nothing to ask when every online device has its projects', () => {
    expect(projectsToLoad([device('known')], { known: [proj('/p')] })).toEqual(
      [],
    );
  });
});
