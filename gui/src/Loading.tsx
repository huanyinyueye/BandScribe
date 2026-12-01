// Loading marks for style B: a dot that beats twice then rests, and
// skeleton blocks shaped like the page that is coming.

export function Heartbeat({ size = 40 }: { size?: number }) {
  return <span className="heartbeat" style={{ width: size, height: size }} aria-hidden="true"><i /></span>;
}

export function PageLoading({ text }: { text: string }) {
  return (
    <div className="page-loading" role="status">
      <Heartbeat size={44} />
      <span>{text}</span>
    </div>
  );
}

const Bone = ({ w, h, r }: { w?: number | string; h: number; r?: number }) =>
  <span className="bone" style={{ width: w ?? '100%', height: h, borderRadius: r }} />;

/** The review workspace while its project or score code loads. */
export function ReviewSkeleton() {
  return (
    <div className="sk-review" role="status" aria-label="正在開啟審譜">
      <div className="sk-bar">
        {[34, 34, 34, 34].map((w, i) => <Bone key={i} w={w} h={28} r={6} />)}
        <Bone w={260} h={34} r={6} />
        <span className="spacer" />
        {[28, 28, 28, 28, 28].map((w, i) => <Bone key={i} w={w} h={28} r={6} />)}
      </div>
      <div className="sk-wave"><Bone h={44} r={4} /></div>
      <div className="sk-body">
        <div className="sk-rail">
          {Array.from({ length: 7 }, (_, i) => (
            <div key={i} className="sk-row"><Bone w={18} h={18} r={4} /><div><Bone w="80%" h={11} /><Bone w="50%" h={9} /></div></div>
          ))}
        </div>
        <div className="sk-sheet">
          <div className="sk-center"><Heartbeat size={44} /></div>
          {Array.from({ length: 4 }, (_, i) => <div key={i} className="sk-staff">{Array.from({ length: 5 }, (_, j) => <i key={j} />)}</div>)}
        </div>
      </div>
    </div>
  );
}

/** The stems page while its project loads. */
export function StemsSkeleton() {
  return (
    <div className="sk-stems" role="status" aria-label="正在讀取分軌">
      <Bone h={56} r={8} />
      {Array.from({ length: 6 }, (_, i) => (
        <div key={i} className="sk-row"><Bone w={18} h={18} r={4} /><div><Bone w={120} h={12} /><Bone w={80} h={9} /></div>
          <Bone w={26} h={22} r={4} /><Bone w={26} h={22} r={4} /></div>
      ))}
    </div>
  );
}
