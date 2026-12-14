// jsdom has no canvas: getContext returns null, which the map treats as
// "nothing to draw". Stubbing it keeps jsdom from logging "not implemented".
HTMLCanvasElement.prototype.getContext = (() => null) as typeof HTMLCanvasElement.prototype.getContext;
