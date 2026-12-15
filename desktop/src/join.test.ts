import { describe, expect, it } from 'vitest';
import { joinLink } from './join';

describe('joinLink', () => {
  it.each([
    [
      'https://rift.example.com#ABCD-1234',
      'https://rift.example.com#ABCD-1234',
    ],
    ['  http://127.0.0.1:8080#x_y-z\n', 'http://127.0.0.1:8080#x_y-z'],
    [
      "curl -fsSL https://github.com/x/rift/releases/download/v0.1.1/install.sh | sh -s -- --join 'https://rift.example.com#ABCD'",
      'https://rift.example.com#ABCD',
    ],
    [
      'riftd join "https://rift.example.com/base#ABCD" --name mbp',
      'https://rift.example.com/base#ABCD',
    ],
  ])('finds the link in %j', (text, want) => {
    expect(joinLink(text)).toBe(want);
  });

  it.each([
    [''],
    ['ABCD-1234'],
    ['https://rift.example.com'],
    ['https://rift.example.com#'],
    ['rift://join?code=ABCD&server=https%3A%2F%2Frift.example.com'],
  ])('rejects %j', (text) => {
    expect(joinLink(text)).toBeNull();
  });
});
