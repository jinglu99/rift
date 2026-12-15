import { checkJoinLink, joinLinkString, parseJoinLink } from './join-link';

describe('parseJoinLink', () => {
  it.each([
    [
      'rift://join?code=abc_D-1&server=http%3A%2F%2F192.168.0.8%3A18080',
      { server: 'http://192.168.0.8:18080', code: 'abc_D-1' },
    ],
    [
      '  rift://join?server=https%3A%2F%2Frift.example.com%2F&code=k  ',
      { server: 'https://rift.example.com', code: 'k' },
    ],
    [
      'rift://join/?code=k&server=https://a.b',
      { server: 'https://a.b', code: 'k' },
    ],
    ['https://rift.example.com#code', null],
    ['rift://join?code=k', null],
    ['rift://join?code=&server=https://a.b', null],
    ['rift://join?code=k&server=ftp://a.b', null],
    ['rift://join?code=a%20b&server=https://a.b', null],
    ['rift://join?code=%E0%A4%A&server=https://a.b', null],
    ['rift://other?code=k&server=https://a.b', null],
  ])('%s', (text, want) => {
    expect(parseJoinLink(text)).toEqual(want);
  });

  it('round-trips through joinLinkString', () => {
    const l = { server: 'http://192.168.0.8:18080', code: 'x-Y_1' };
    expect(parseJoinLink(joinLinkString(l))).toEqual(l);
  });

  it('rejects non-string route params', () => {
    expect(checkJoinLink(['https://a.b'], 'k')).toBeNull();
    expect(checkJoinLink('https://a.b', undefined)).toBeNull();
  });
});
