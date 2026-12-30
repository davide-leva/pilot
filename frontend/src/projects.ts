export const projectLink = (p, section = 'overview') =>
  '#/deployment/projects/' + p.id + '/' + section
export const refName = (name) => name.toLowerCase().replaceAll('_', '-')
