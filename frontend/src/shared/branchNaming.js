// Branch naming formats (BranchNaming in internal/core/branchnaming.go). Go names the branches
// and previews them; this only labels the formats and tells which fields a format needs.
export const branchFormats = [
  { id: '', name: 'Orchestra Default', template: 'orchestra/{session}' },
  { id: 'identifier-title', name: 'Identifier and Title', template: '{identifier}-{title}' },
  { id: 'username', name: 'Username/Identifier-Title', template: '{username}/{identifier}-{title}' },
  { id: 'type', name: 'Type/Identifier-Title', template: '{type}/{identifier}-{title}' },
  { id: 'custom', name: 'Custom' },
]
export const branchFormatName = (id = '') => branchFormats.find((f) => f.id === id)?.name || 'Orchestra Default'
export const branchNamingUses = (naming, variable) => {
  const template =
    naming?.format === 'custom'
      ? naming.template || ''
      : branchFormats.find((f) => f.id === (naming?.format || ''))?.template
  return !!template?.includes('{' + variable + '}')
}
