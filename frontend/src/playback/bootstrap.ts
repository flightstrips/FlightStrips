import { installPlaybackClock, playbackClock } from './clock';

installPlaybackClock(playbackClock);
// Load the board after its isolated clock is installed. No live app bootstrap,
// auth provider, router, analytics, update checker or service-worker registration.
void import('./main');
