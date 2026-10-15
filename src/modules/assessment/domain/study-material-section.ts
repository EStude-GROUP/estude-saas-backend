export function formatStudyMaterialSection(
  section: Record<string, unknown>,
  field: 'theory' | 'diagnosis',
  includePage = false,
): string {
  const title = typeof section.title === 'string' ? section.title : 'Mục cần ôn';
  const content = typeof section[field] === 'string' ? section[field] : '';
  const page =
    includePage &&
    typeof section.page === 'number' &&
    Number.isInteger(section.page) &&
    section.page > 0
      ? ` · trang ${section.page}`
      : '';
  return `${title}${page}: ${content}`;
}
