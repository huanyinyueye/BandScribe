// The page loader: the shape loader (shared/Loader.tsx) over a line saying what loads.
import { ShapeLoader } from '../shared/Loader';

export function PageLoading({ text }: { text: string }) {
  return (
    <div className="page-loading" role="status">
      <ShapeLoader size={64} contained />
      <span>{text}</span>
    </div>
  );
}
