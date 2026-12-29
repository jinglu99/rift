// A heading names the task it is about as a link to rift-task:<id>, which internal/boss/guide.go asks for.
const link =
  /\[((?:[^[\]\n]|\[[^[\]\n]*\])*)\]\(\s*<?rift-task:([\w-]*)[^)\n]*\)/g;
const bare = /\s*[（(<]?rift-task:([\w-]*)[)）>]?/g;

// hideTasks takes the numbers of tasks out of a text that is shown.
export const hideTasks = (text: string): string =>
  text.includes('rift-task:')
    ? text
        .replace(link, (_, label: string) => (label === '任务' ? '' : label))
        .replace(bare, '')
        .replace(/^(#{1,6} .*?)[ \t]+$/gm, '$1')
    : text;
