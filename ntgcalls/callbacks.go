package ntgcalls

func (ctx *Client) OnStreamEnd(callback StreamEndCallback) {
	ctx.mutex.Lock()
	defer ctx.mutex.Unlock()
	ctx.streamEndCallbacks = append(ctx.streamEndCallbacks, callback)
}

func (ctx *Client) OnUpgrade(callback UpgradeCallback) {
	ctx.mutex.Lock()
	defer ctx.mutex.Unlock()
	ctx.upgradeCallbacks = append(ctx.upgradeCallbacks, callback)
}

func (ctx *Client) OnConnectionChange(callback ConnectionChangeCallback) {
	ctx.mutex.Lock()
	defer ctx.mutex.Unlock()
	ctx.connectionChangeCallbacks = append(ctx.connectionChangeCallbacks, callback)
}

func (ctx *Client) OnRequestBroadcastTimestamp(callback BroadcastTimestampCallback) {
	ctx.mutex.Lock()
	defer ctx.mutex.Unlock()
	ctx.broadcastTimestampCallbacks = append(ctx.broadcastTimestampCallbacks, callback)
}

func (ctx *Client) OnRequestBroadcastPart(callback BroadcastPartCallback) {
	ctx.mutex.Lock()
	defer ctx.mutex.Unlock()
	ctx.broadcastPartCallbacks = append(ctx.broadcastPartCallbacks, callback)
}

func (ctx *Client) copyStreamEndCallbacks() []StreamEndCallback {
	ctx.mutex.RLock()
	defer ctx.mutex.RUnlock()
	return append([]StreamEndCallback(nil), ctx.streamEndCallbacks...)
}

func (ctx *Client) copyUpgradeCallbacks() []UpgradeCallback {
	ctx.mutex.RLock()
	defer ctx.mutex.RUnlock()
	return append([]UpgradeCallback(nil), ctx.upgradeCallbacks...)
}

func (ctx *Client) copyConnectionChangeCallbacks() []ConnectionChangeCallback {
	ctx.mutex.RLock()
	defer ctx.mutex.RUnlock()
	return append([]ConnectionChangeCallback(nil), ctx.connectionChangeCallbacks...)
}

func (ctx *Client) copyBroadcastTimestampCallbacks() []BroadcastTimestampCallback {
	ctx.mutex.RLock()
	defer ctx.mutex.RUnlock()
	return append([]BroadcastTimestampCallback(nil), ctx.broadcastTimestampCallbacks...)
}

func (ctx *Client) copyBroadcastPartCallbacks() []BroadcastPartCallback {
	ctx.mutex.RLock()
	defer ctx.mutex.RUnlock()
	return append([]BroadcastPartCallback(nil), ctx.broadcastPartCallbacks...)
}
