import React from 'react'

// Stand-in for Docusaurus's @theme/Admonition, used by the design notes.
export default function Admonition({ type = 'note', title, children }) {
  return React.createElement(
    'div',
    { className: 'admonition admonition-' + type },
    title ? React.createElement('strong', null, title) : null,
    children
  )
}
