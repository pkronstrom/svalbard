import React from 'react'
import { createRoot } from 'react-dom/client'
import { Editor } from '@freesewing/react/components/Editor'
import { BackendContextProvider } from '@freesewing/react/context/Backend'

// The backend is switched off. The provider still needs a URL; the discard
// port on loopback makes any stray call fail at once without leaving the machine.
const offlineBackend = 'http://127.0.0.1:9'

function App() {
  return (
    <BackendContextProvider url={offlineBackend}>
      <Editor
        config={{ enableBackend: false }}
        setTitle={(title) => {
          document.title = title
        }}
      />
    </BackendContextProvider>
  )
}

createRoot(document.getElementById('root')).render(<App />)
