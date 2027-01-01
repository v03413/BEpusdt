(function () {
    'use strict';

    var WEB3 = '/checkout/tokenpay/assets/web3icons';
    var POLL_INTERVAL = 5000;

    var SVG_SEARCH = '<svg class="dropdown-search-icon" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="11" cy="11" r="8"/><line x1="21" y1="21" x2="16.65" y2="16.65"/></svg>';
    var SVG_CHECK = '<svg class="item-check-icon" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round"><polyline points="20 6 9 17 4 12"/></svg>';
    var SVG_CANCELED = '<svg width="32" height="32" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><circle cx="12" cy="12" r="10"/><path d="M15 9l-6 6"/><path d="M9 9l6 6"/></svg>';
    var SVG_TIMEOUT = '<svg width="32" height="32" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><circle cx="12" cy="12" r="10"/><polyline points="12 6 12 12 16 14"/></svg>';

    var tradeId = resolveTradeId();
    var methods = [];
    var networkSort = '';
    var selCur = '';
    var selMethod = null;
    var order = null;
    var statusTimer = null;
    var countdownTimer = null;
    var qrAmount = '';

    function byId(id) { return document.getElementById(id); }

    function resolveTradeId() {
        var injected = typeof window.__BEPUSDT_TRADE_ID__ === 'string' ? window.__BEPUSDT_TRADE_ID__.trim() : '';
        if (injected) return injected;
        var parts = window.location.pathname.replace(/\/+$/, '').split('/');
        return parts.length ? parts[parts.length - 1] : '';
    }

    function pad(n) { return ('0' + n).slice(-2); }

    function showToast(msg, type) {
        var el = byId('cmusToast');
        if (!el) return;
        el.textContent = msg;
        el.className = 'toast ' + (type || '');
        void el.offsetWidth;
        el.classList.add('show');
        clearTimeout(el._hideTimer);
        el._hideTimer = setTimeout(function () { el.classList.remove('show'); }, 3000);
    }

    function copyText(text, msg) {
        if (!text) return;
        var done = function () { showToast(msg || '已复制', 'success'); };
        var fallback = function () {
            var ta = document.createElement('textarea');
            ta.value = text;
            ta.style.cssText = 'position:fixed;opacity:0;top:0;left:0;';
            document.body.appendChild(ta);
            ta.select();
            try { document.execCommand('copy'); done(); }
            catch (e) { showToast('复制失败，请手动选择复制', 'error'); }
            document.body.removeChild(ta);
        };
        if (navigator.clipboard && navigator.clipboard.writeText) {
            navigator.clipboard.writeText(text).then(done).catch(fallback);
        } else {
            fallback();
        }
    }

    function tokenIcon(currency) { return WEB3 + '/token/' + String(currency || '').toUpperCase() + '.svg'; }
    function netIcon(network) { return WEB3 + '/network/' + String(network || '').toLowerCase() + '.svg'; }

    function closeAll() {
        document.querySelectorAll('.select-dropdown.open').forEach(function (d) { d.classList.remove('open'); });
        document.querySelectorAll('.select-trigger.open').forEach(function (t) { t.classList.remove('open'); });
    }

    function setTrigger(trigger, item) {
        var oldImg = trigger.querySelector('.select-img');
        if (oldImg) oldImg.remove();
        var img = document.createElement('img');
        img.className = 'select-img';
        img.src = item.iconSrc;
        img.alt = '';
        img.addEventListener('error', function () { img.style.visibility = 'hidden'; });
        trigger.insertBefore(img, trigger.firstChild);
        var txt = trigger.querySelector('.select-text');
        if (txt) { txt.textContent = item.label; txt.classList.remove('placeholder'); }
    }

    function resetTrigger(id, placeholder) {
        var w = byId(id);
        if (!w) return;
        var trigger = w.querySelector('.select-trigger');
        if (!trigger) return;
        var img = trigger.querySelector('.select-img');
        if (img) img.remove();
        var txt = trigger.querySelector('.select-text');
        if (txt) { txt.textContent = placeholder; txt.classList.add('placeholder'); }
        var list = w.querySelector('.dropdown-list');
        if (list) list.querySelectorAll('.dropdown-item').forEach(function (d) { d.classList.remove('selected'); });
    }

    function buildDropdown(id, items, onSelect, placeholder) {
        var w = byId(id);
        if (!w) return;
        var trigger = w.querySelector('.select-trigger');
        var dd = w.querySelector('.select-dropdown');
        if (!trigger || !dd) return;

        dd.innerHTML =
            '<div class="dropdown-search-wrap">' + SVG_SEARCH +
            '<input class="dropdown-search" type="text" placeholder="搜索" autocomplete="off"></div>' +
            '<div class="dropdown-list"></div>';
        var search = dd.querySelector('.dropdown-search');
        var list = dd.querySelector('.dropdown-list');

        function syncTrigger() {
            var selected = null;
            items.forEach(function (it) { if (it.selected) selected = it; });
            if (selected) {
                setTrigger(trigger, selected);
                return;
            }
            var oldImg = trigger.querySelector('.select-img');
            if (oldImg) oldImg.remove();
            var txt = trigger.querySelector('.select-text');
            if (txt) {
                txt.textContent = placeholder || '';
                txt.classList.add('placeholder');
            }
        }

        function render(filter) {
            list.innerHTML = '';
            var kw = String(filter || '').trim().toLowerCase();
            var arr = kw ? items.filter(function (it) { return it.label.toLowerCase().indexOf(kw) !== -1; }) : items;
            if (!arr.length) {
                var empty = document.createElement('div');
                empty.className = 'dropdown-empty';
                empty.textContent = '无匹配结果';
                list.appendChild(empty);
                return;
            }
            arr.forEach(function (it) {
                var el = document.createElement('div');
                el.className = 'dropdown-item' + (it.selected ? ' selected' : '');
                el.dataset.value = it.value;
                el.innerHTML =
                    '<img src="' + it.iconSrc + '" alt="" class="item-img" onerror="this.style.visibility=\'hidden\'">' +
                    '<span class="item-label"></span>' +
                    (it.badge ? '<span class="item-badge"></span>' : '') +
                    SVG_CHECK;
                el.querySelector('.item-label').textContent = it.label;
                if (it.badge) el.querySelector('.item-badge').textContent = it.badge;
                el.addEventListener('click', function (e) {
                    e.stopPropagation();
                    list.querySelectorAll('.dropdown-item').forEach(function (d) { d.classList.remove('selected'); });
                    el.classList.add('selected');
                    items.forEach(function (x) { x.selected = false; });
                    it.selected = true;
                    setTrigger(trigger, it);
                    closeAll();
                    if (onSelect) onSelect(it);
                });
                list.appendChild(el);
            });
        }

        syncTrigger();

        dd._render = render;
        dd._search = search;

        if (!trigger.dataset.bound) {
            trigger.dataset.bound = '1';
            trigger.addEventListener('click', function (e) {
                e.stopPropagation();
                var wasOpen = dd.classList.contains('open');
                closeAll();
                if (wasOpen) return;
                dd.classList.add('open');
                trigger.classList.add('open');
                if (dd._search) dd._search.value = '';
                if (dd._render) dd._render('');
                if (dd._search) dd._search.focus();
            });
        }
        search.addEventListener('input', function () { render(this.value); });
        search.addEventListener('click', function (e) { e.stopPropagation(); });

        render('');
    }

    function sortMethodsByNetwork(list, sort) {
        if (!Array.isArray(list) || typeof sort !== 'string' || !sort.trim()) return list;
        var sortIndex = Object.create(null);
        var rank = 0;
        sort.split(',').forEach(function (network) {
            var key = network.trim();
            if (!key || Object.prototype.hasOwnProperty.call(sortIndex, key)) return;
            sortIndex[key] = rank++;
        });
        if (!rank) return list;
        return list.map(function (method, index) {
            var network = method && typeof method.network === 'string' ? method.network.trim() : '';
            var configured = Object.prototype.hasOwnProperty.call(sortIndex, network);
            return { method: method, index: index, configured: configured, rank: configured ? sortIndex[network] : -1 };
        }).sort(function (a, b) {
            if (a.configured !== b.configured) return a.configured ? -1 : 1;
            if (a.configured && a.rank !== b.rank) return a.rank - b.rank;
            return a.index - b.index;
        }).map(function (item) { return item.method; });
    }

    function renderNetworkSelector() {
        var list = selCur ? sortMethodsByNetwork(methods.filter(function (m) { return m.currency === selCur; }), networkSort) : [];
        buildDropdown('networkSelect', list.map(function (m) {
            return {
                value: m.token_net_name,
                label: String(m.token_net_name || '').toUpperCase(),
                iconSrc: netIcon(m.network),
                badge: m.is_popular ? '热门' : '',
                selected: !!(selMethod && selMethod.token_net_name === m.token_net_name),
                method: m
            };
        }), function (it) {
            selMethod = it.method;
            updatePayBtn();
        }, '选择网络');
    }

    function renderMethodSelectors() {
        if (!methods.length) return;
        var currencies = [];
        methods.forEach(function (m) {
            if (m.currency && currencies.indexOf(m.currency) === -1) currencies.push(m.currency);
        });
        buildDropdown('currencySelect', currencies.map(function (c) {
            return { value: c, label: c, iconSrc: tokenIcon(c), selected: c === selCur };
        }), function (it) {
            selCur = it.value;
            selMethod = null;
            resetTrigger('networkSelect', '选择网络');
            renderNetworkSelector();
            updatePayBtn();
        }, '选择币种');
        renderNetworkSelector();
    }

    function updatePayBtn() {
        var btn = byId('payBtn');
        if (btn) btn.disabled = !selMethod;
    }

    function fetchMethods() {
        return fetch('/api/v1/pay/methods', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ trade_id: tradeId })
        })
            .then(function (r) { return r.json(); })
            .then(function (res) {
                if (res && res.status_code === 200 && res.data && Array.isArray(res.data.methods) && res.data.methods.length) {
                    methods = res.data.methods;
                    networkSort = typeof res.data.network_sort === 'string' ? res.data.network_sort : '';
                    renderMethodSelectors();
                    return;
                }
                methods = [];
                networkSort = '';
                showToast((res && res.message) || '无法加载付款网络', 'error');
            })
            .catch(function () { showToast('网络错误，请稍后重试', 'error'); });
    }

    function createTransaction() {
        if (order && order.status && order.status !== 1) {
            showToast('当前订单状态不允许继续付款', 'error');
            return;
        }
        if (!selMethod) return;
        fetch('/api/v1/pay/update-order', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ trade_id: tradeId, currency: selMethod.currency, network: selMethod.network })
        })
            .then(function (r) { return r.json(); })
            .then(function (res) {
                if (res && res.status_code === 200 && res.data && res.data.payment_url) {
                    window.location.href = res.data.payment_url;
                } else {
                    showToast((res && res.message) || '创建交易失败', 'error');
                }
            })
            .catch(function () { showToast('网络错误，请稍后重试', 'error'); });
    }

    function stopCountdown() {
        if (countdownTimer) { clearInterval(countdownTimer); countdownTimer = null; }
    }

    function stopStatusCheck() {
        if (statusTimer) { clearInterval(statusTimer); statusTimer = null; }
    }

    function stopTimers() {
        stopCountdown();
        stopStatusCheck();
    }

    function startCountdown(el, expiredAt, createdAt, onExpire) {
        stopCountdown();
        if (!el || !expiredAt) return;
        var total = expiredAt - createdAt;
        if (total <= 0) total = 1;
        function tick() {
            var rem = Math.max(0, expiredAt - Math.floor(Date.now() / 1000));
            el.textContent = pad(Math.floor(rem / 3600)) + ':' + pad(Math.floor((rem % 3600) / 60)) + ':' + pad(rem % 60);
            var pct = rem / total;
            el.classList.toggle('warn', pct > 0.1 && pct <= 0.3);
            el.classList.toggle('danger', pct <= 0.1);
            if (rem <= 0) {
                stopCountdown();
                if (onExpire) onExpire();
            }
        }
        tick();
        countdownTimer = setInterval(tick, 1000);
    }

    function startStatusCheck() {
        stopStatusCheck();
        statusTimer = setInterval(checkStatus, POLL_INTERVAL);
        checkStatus();
    }

    function setStatusText(text) {
        var el = byId('statusText');
        if (el) el.textContent = text;
    }

    function checkStatus() {
        if (!tradeId) return;
        fetch('/api/v1/pay/info', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ trade_id: tradeId })
        })
            .then(function (r) { return r.json(); })
            .then(function (res) {
                if (!res || res.status_code !== 200 || !res.data) return;
                var d = res.data;
                if (d.status === 5) {
                    setStatusText('等待链上确认');
                    showConfirming();
                } else if (d.status === 2) {
                    stopTimers();
                    hideConfirming();
                    showSuccess(d);
                } else if (d.status === 4) {
                    stopTimers();
                    hideConfirming();
                    showCanceled(d);
                } else if (d.status === 3) {
                    stopTimers();
                    hideConfirming();
                    showTimeout(d);
                }
            })
            .catch(function () {});
    }

    function showConfirming() {
        var modal = byId('confirmingModal');
        if (modal && modal.style.display === 'none') modal.style.display = 'flex';
    }

    function hideConfirming() {
        var modal = byId('confirmingModal');
        if (modal) modal.style.display = 'none';
    }

    function showSuccess(data) {
        var modal = byId('successModal');
        if (!modal) return;
        var d = data || order || {};
        var txUrl = d.trade_url || '';
        var section = byId('txHashSection');
        if (section) {
            if (txUrl) {
                section.style.display = 'block';
                var link = byId('txHashLink');
                if (link) link.href = txUrl;
                var disp = byId('txHashDisplayText');
                if (disp) disp.textContent = txUrl.length > 40 ? txUrl.slice(0, 20) + '...' + txUrl.slice(-16) : txUrl;
            } else {
                section.style.display = 'none';
            }
        }
        var ret = d.redirect_url || (order && order.redirect_url) || '';
        var btn = byId('returnBtn');
        if (btn) {
            if (ret) {
                btn.href = ret;
                btn.style.display = '';
            } else {
                btn.style.display = 'none';
            }
        }
        setStatusText('支付成功');
        modal.style.display = 'flex';
        showToast('支付成功', 'success');
    }

    function buildResultModal(id, iconClass, iconSvg, title, message, linkText) {
        var modal = document.createElement('div');
        modal.id = id;
        modal.className = 'modal-overlay';
        modal.innerHTML =
            '<div class="modal-card"><div class="modal-body">' +
            '<div class="modal-icon ' + iconClass + '">' + iconSvg + '</div>' +
            '<div class="modal-title"></div>' +
            '<p class="modal-subtitle"></p>' +
            '<a class="return-btn" href="#"></a>' +
            '</div></div>';
        modal.querySelector('.modal-title').textContent = title;
        modal.querySelector('.modal-subtitle').innerHTML = message;
        var link = modal.querySelector('.return-btn');
        link.textContent = linkText;
        document.body.appendChild(modal);
        return modal;
    }

    function hideStages() {
        var selection = byId('selectionStage');
        var payment = byId('paymentStage');
        var loading = byId('loadingStage');
        if (selection) selection.style.display = 'none';
        if (payment) payment.style.display = 'none';
        if (loading) loading.style.display = 'none';
    }

    function showCanceled(data) {
        stopTimers();
        hideConfirming();
        hideStages();
        var modal = byId('canceledModal');
        if (!modal) {
            modal = buildResultModal('canceledModal', 'canceled', SVG_CANCELED, '订单已取消',
                '该订单已取消，不能继续付款。<br>如需支付，请重新发起订单。', '返回商户平台');
        }
        var ret = (data && data.redirect_url) || (order && order.redirect_url) || '/';
        var link = modal.querySelector('.return-btn');
        if (link) link.href = ret;
        modal.style.display = 'flex';
        showToast('订单已取消', 'error');
    }

    function showTimeout(data) {
        stopTimers();
        hideConfirming();
        hideStages();
        var modal = byId('timeoutModal');
        if (!modal) {
            modal = buildResultModal('timeoutModal', 'timeout', SVG_TIMEOUT, '支付已超时',
                '很抱歉，支付时间已超时。<br>请重新发起支付。', '返回商户平台');
        }
        var ret = (data && data.redirect_url) || (order && order.redirect_url) || '/';
        var link = modal.querySelector('.return-btn');
        if (link) link.href = ret;
        modal.style.display = 'flex';
    }

    function renderQrCode(text) {
        var box = byId('qrcode');
        if (!box) return;
        var jq = window.jQuery;
        if (!jq || !jq.fn || !jq.fn.qrcode) {
            box.textContent = '二维码组件加载失败，请刷新页面重试，或直接复制收款地址。';
            return;
        }
        jq(box).empty().qrcode({ text: text || '', width: 200, height: 200 });
    }

    function renderWalletAddress(value) {
        var el = byId('walletAddress');
        if (!el) return;
        var address = value == null || value === '' ? '--' : String(value);
        el.textContent = '';
        if (address === '--') {
            el.textContent = address;
            return;
        }
        function appendPart(text, emphasized) {
            var part = document.createElement('span');
            part.textContent = text;
            if (emphasized) part.className = 'address-emphasis';
            el.appendChild(part);
        }
        if (address.length <= 10) {
            appendPart(address, true);
            return;
        }
        appendPart(address.slice(0, 4), true);
        appendPart(address.slice(4, -6), false);
        appendPart(address.slice(-6), true);
    }

    function updateQrPaymentLogo(currencyValue, networkValue) {
        var badge = byId('qrPaymentLogo');
        var tokenLogo = byId('qrTokenLogo');
        var networkLogo = byId('qrNetworkLogo');
        if (!badge || !tokenLogo || !networkLogo) return;

        var currency = currencyValue == null ? '' : String(currencyValue).trim().toUpperCase();
        var network = networkValue == null ? '' : String(networkValue).trim().toLowerCase();
        badge.style.display = 'none';
        tokenLogo.removeAttribute('src');
        networkLogo.style.display = 'none';
        networkLogo.removeAttribute('src');
        tokenLogo.onload = null;
        tokenLogo.onerror = null;
        networkLogo.onload = null;
        networkLogo.onerror = null;
        if (!currency) return;

        tokenLogo.onerror = function () {
            badge.style.display = 'none';
            tokenLogo.removeAttribute('src');
        };
        tokenLogo.onload = function () { badge.style.display = 'flex'; };
        tokenLogo.src = tokenIcon(currency);

        if (!network) return;
        networkLogo.onerror = function () {
            networkLogo.style.display = 'none';
            networkLogo.removeAttribute('src');
        };
        networkLogo.onload = function () { networkLogo.style.display = 'block'; };
        networkLogo.src = netIcon(network);
    }

    function updateReselectButton() {
        var btn = byId('reselectPaymentBtn');
        if (!btn) return;
        btn.style.display = order && order.reselect ? 'flex' : 'none';
    }

    function hideLoading() {
        var loading = byId('loadingStage');
        if (loading) loading.style.display = 'none';
    }

    function renderSelection() {
        var d = order;
        hideLoading();
        stopTimers();
        hideConfirming();
        var payment = byId('paymentStage');
        var selection = byId('selectionStage');
        if (payment) payment.style.display = 'none';
        if (selection) selection.style.display = 'grid';
        byId('orderMoneyS').textContent = d.money || '--';
        byId('orderFiatS').textContent = d.fiat || '';
        byId('orderIdS').textContent = d.order_id || '--';
        var ready = methods.length ? Promise.resolve() : fetchMethods();
        ready.then(updatePayBtn);
    }

    function renderPayment() {
        var d = order;
        hideLoading();
        var selection = byId('selectionStage');
        var payment = byId('paymentStage');
        if (selection) selection.style.display = 'none';
        if (payment) payment.style.display = 'grid';

        var networkInfo = d.network || {};
        var selected = d.selected_payment || {};
        var currency = networkInfo.crypto || selected.currency || 'USDT';
        var netName = networkInfo.name || selected.token_net_name || '';
        var network = networkInfo.network || selected.network || '';
        var amount = d.actual_amount || '--';
        var paymentAddress = d.token || d.address || '';
        qrAmount = amount;
        selCur = currency;
        selMethod = null;

        byId('orderMoneyQ').textContent = d.money || '--';
        byId('orderFiatQ').textContent = d.fiat || '';
        byId('payAmountQ').textContent = amount + ' ' + currency;
        byId('payNetworkQ').textContent = '区块网络 · ' + (netName || network || '--');

        var payNetworkIcon = byId('payNetworkIcon');
        if (payNetworkIcon) {
            payNetworkIcon.hidden = !network;
            payNetworkIcon.onerror = function () { payNetworkIcon.hidden = true; };
            if (network) payNetworkIcon.src = netIcon(network);
            else payNetworkIcon.removeAttribute('src');
        }

        byId('networkPill').textContent = netName || network || '--';
        byId('coinName').textContent = currency;
        byId('coinIcon').textContent = String(currency).charAt(0).toUpperCase();
        byId('orderIdQ').textContent = d.order_id || '--';
        setStatusText('等待付款');

        renderWalletAddress(paymentAddress);
        renderQrCode(paymentAddress);
        updateQrPaymentLogo(currency, network);
        updateReselectButton();

        startCountdown(byId('timerDisplayQ'), parseInt(d.expired_at, 10) || 0, parseInt(d.created_at, 10) || 0, showTimeout);
        startStatusCheck();
    }

    function loadOrder() {
        fetch('/api/v1/pay/info', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ trade_id: tradeId })
        })
            .then(function (r) { return r.json(); })
            .then(function (res) {
                hideLoading();
                if (!res || res.status_code !== 200 || !res.data) {
                    showToast((res && res.message) || '加载订单失败', 'error');
                    return;
                }
                order = res.data;
                if (order.status === 4) { showCanceled(order); return; }
                if (order.status === 3) { showTimeout(order); return; }
                if (!order.trade_type || !order.token) renderSelection();
                else renderPayment();
            })
            .catch(function () {
                hideLoading();
                showToast('网络错误，请稍后重试', 'error');
            });
    }

    document.addEventListener('DOMContentLoaded', function () {
        if (!tradeId) {
            hideLoading();
            showToast('缺少订单编号', 'error');
            return;
        }
        document.addEventListener('click', closeAll);

        var payBtn = byId('payBtn');
        if (payBtn) payBtn.addEventListener('click', createTransaction);

        var copyAmountBtn = byId('copyAmountQBtn');
        if (copyAmountBtn) copyAmountBtn.addEventListener('click', function () {
            if (qrAmount) copyText(qrAmount, '金额已复制');
        });

        var copyAddressBtn = byId('copyAddressBtn');
        if (copyAddressBtn) copyAddressBtn.addEventListener('click', function () {
            var el = byId('walletAddress');
            if (el && el.textContent && el.textContent !== '--') copyText(el.textContent, '地址已复制');
        });

        var copyOrderBtn = byId('copyOrderBtn');
        if (copyOrderBtn) copyOrderBtn.addEventListener('click', function () {
            var el = byId('orderIdQ');
            if (el && el.textContent && el.textContent !== '--') copyText(el.textContent, '订单号已复制');
        });

        var reselectBtn = byId('reselectPaymentBtn');
        if (reselectBtn) reselectBtn.addEventListener('click', function () {
            if (order) renderSelection();
        });

        loadOrder();
    });
})();
