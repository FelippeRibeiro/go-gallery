import { Navigate } from 'react-router-dom'

/** /gallery listava os mesmos álbuns de /discover; mantida só para links antigos. */
export default function PublicGallery() {
  return <Navigate to="/discover" replace />
}
