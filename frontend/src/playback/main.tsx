import { createRoot } from 'react-dom/client';
import '@/index.css';
import './playback.css';
import { BoardReplay } from './replay';
import { playbackClock } from './clock';
import { attachPlaybackBridge } from './bridge';
import { PlaybackBoard } from './PlaybackBoard';

const replay = new BoardReplay(playbackClock);
createRoot(document.getElementById('root')!).render(<PlaybackBoard replay={replay}/>);
const detach = attachPlaybackBridge(replay);
window.addEventListener('pagehide', detach, {once: true});
