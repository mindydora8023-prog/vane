package dev.vane.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.vane.data.ConnectionRecordDto
import dev.vane.data.ConnectionsViewDto
import dev.vane.data.FoldPosture
import dev.vane.data.SnapshotDto
import dev.vane.data.VaneFormatters
import dev.vane.ui.components.UiHumanizers
import dev.vane.ui.components.VaneGroupedCard
import dev.vane.ui.components.VaneInsetDivider
import dev.vane.ui.components.VaneSearchBar
import dev.vane.ui.components.VaneSegmentedControl
import dev.vane.ui.components.VaneSheetDragHandle
import dev.vane.ui.components.groupedItemShape
import dev.vane.ui.components.vaneSpringOverscroll
import dev.vane.ui.postureHorizontalPadding
import dev.vane.ui.postureMaxWidth
import dev.vane.ui.theme.RegionOrSemanticLead
import dev.vane.ui.theme.VaneIcons
import dev.vane.ui.theme.VaneTheme
import dev.vane.ui.theme.VaneTypo

/**
 * Borderless Inset-Grouped Connections Screen:
 * - Top bar: single borderless search slot + compact borderless `活动 / 近期` groove + pure text `清空`.
 * - Single borderless 18.dp rounded white card hosting single-column connection rows
 *   (Left: primary domain/IP + light-gray app package; Right: clean outbound name capped at 168.dp + `tnum` traffic).
 */
@Composable
fun ConnectionsScreen(
    posture: FoldPosture,
    snapshot: SnapshotDto,
    connections: ConnectionsViewDto,
    onCloseConnection: (String) -> Unit,
    onCloseAllConnections: () -> Unit,
    onQuickAssignRoute: (matchTokens: List<String>, to: String) -> Unit,
) {
    val colors = VaneTheme.colors
    var searchQuery by remember { mutableStateOf("") }
    var showClosed by remember { mutableStateOf(false) }
    var activeSheetConn by remember { mutableStateOf<ConnectionRecordDto?>(null) }

    val sourceList = if (showClosed) connections.closed else connections.active
    val filtered = remember(sourceList, searchQuery) {
        val q = searchQuery.trim().lowercase()
        if (q.isEmpty()) {
            sourceList
        } else {
            sourceList.filter { c ->
                c.destination.lowercase().contains(q) ||
                    c.domain.lowercase().contains(q) ||
                    c.ip.lowercase().contains(q) ||
                    c.app.lowercase().contains(q) ||
                    c.outbound.lowercase().contains(q)
            }
        }
    }

    val hPad = postureHorizontalPadding(posture)
    val maxW = if (posture == FoldPosture.INNER_LANDSCAPE) 760.dp else postureMaxWidth(posture)

    Box(
        modifier = Modifier
            .fillMaxSize()
            .padding(horizontal = hPad),
        contentAlignment = Alignment.TopCenter,
    ) {
        Column(
            modifier = Modifier
                .widthIn(max = maxW)
                .fillMaxSize(),
        ) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(top = 6.dp, bottom = 12.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                VaneSearchBar(
                    query = searchQuery,
                    onQueryChange = { searchQuery = it },
                    placeholder = "搜索域名、IP 或应用",
                    height = 36.dp,
                    modifier = Modifier.weight(1f),
                )

                Spacer(Modifier.width(10.dp))

                VaneSegmentedControl(
                    options = listOf(
                        false to "活动 ${connections.active.size}",
                        true to "近期 ${connections.closed.size}",
                    ),
                    selected = showClosed,
                    onSelect = { showClosed = it },
                    height = 36.dp,
                    modifier = Modifier.width(if (posture == FoldPosture.OUTER_PORTRAIT) 132.dp else 148.dp),
                )

                Spacer(Modifier.width(8.dp))

                val canClear = connections.active.isNotEmpty()
                Text(
                    text = "清空",
                    style = VaneTypo.tabular(
                        size = 14.sp,
                        weight = FontWeight.Medium,
                        color = if (canClear) colors.accent else colors.textMuted,
                    ),
                    maxLines = 1,
                    modifier = Modifier
                        .clip(RoundedCornerShape(8.dp))
                        .clickable(enabled = canClear, role = Role.Button, onClick = onCloseAllConnections)
                        .padding(horizontal = 6.dp, vertical = 6.dp),
                )
            }

            val connListState = rememberLazyListState()
            LazyColumn(
                state = connListState,
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth()
                    .vaneSpringOverscroll(connListState),
                contentPadding = PaddingValues(bottom = 28.dp),
            ) {
                if (filtered.isEmpty()) {
                    item(key = "conn_empty", contentType = "empty") {
                        VaneGroupedCard {
                            Column(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(horizontal = 18.dp, vertical = 22.dp),
                            ) {
                                Text(
                                    text = if (showClosed) "暂无近期连接记录" else "当前无活动连接",
                                    style = VaneTypo.tabular(
                                        size = 15.sp,
                                        weight = FontWeight.Medium,
                                        color = colors.textPrimary,
                                    ),
                                )
                                Spacer(Modifier.height(4.dp))
                                Text(
                                    text = if (searchQuery.isNotBlank()) {
                                        "未找到匹配的域名或应用包名"
                                    } else {
                                        "开启 VPN 后访问网络，实时连接与所属应用将显示于此"
                                    },
                                    style = VaneTypo.tabular(size = 13.sp, color = colors.textSecondary),
                                )
                            }
                        }
                    }
                } else {
                    itemsIndexed(
                        items = filtered,
                        key = { _, c -> c.id },
                        contentType = { _, _ -> "conn_row" },
                    ) { index, conn ->
                        val shape = groupedItemShape(index, filtered.size)
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(shape)
                                .background(colors.surface),
                        ) {
                            ConnectionGroupedRow(
                                conn = conn,
                                snapshot = snapshot,
                                onClick = { activeSheetConn = conn },
                            )
                            if (index < filtered.lastIndex) {
                                VaneInsetDivider(startIndent = 16.dp, endIndent = 16.dp)
                            }
                        }
                    }
                }
            }
        }
    }

    val targetConn = activeSheetConn
    if (targetConn != null) {
        ConnectionActionSheet(
            conn = targetConn,
            snapshot = snapshot,
            onDismiss = { activeSheetConn = null },
            onAssignRoute = { token, target ->
                onQuickAssignRoute(listOf(token), target)
                activeSheetConn = null
            },
            onCloseConn = {
                onCloseConnection(targetConn.id)
                activeSheetConn = null
            },
        )
    }
}

@Composable
private fun ConnectionGroupedRow(
    conn: ConnectionRecordDto,
    snapshot: SnapshotDto,
    onClick: () -> Unit,
) {
    val colors = VaneTheme.colors
    val hostTitle = remember(conn) { UiHumanizers.displayConnectionHost(conn) }
    val outboundLabel = remember(snapshot, conn.outbound, conn.chains) {
        UiHumanizers.displayConnectionOutbound(snapshot, conn)
    }
    val subLine = remember(conn.app, conn.network) {
        listOfNotNull(
            conn.app.takeIf { it.isNotBlank() },
            conn.network.uppercase().takeIf { it.isNotBlank() },
        ).joinToString(" · ")
    }
    val outboundColor = when (outboundLabel) {
        "拦截" -> colors.danger
        "直连" -> colors.textSecondary
        else -> colors.textPrimary
    }

    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 16.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(modifier = Modifier.weight(1f)) {
            Text(
                text = hostTitle,
                style = VaneTypo.tabular(
                    size = 15.sp,
                    weight = FontWeight.Normal,
                    color = colors.textPrimary,
                ),
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            if (subLine.isNotEmpty()) {
                Spacer(Modifier.height(3.dp))
                Text(
                    text = subLine,
                    style = VaneTypo.tabular(size = 12.sp, color = colors.textMuted),
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }

        Spacer(Modifier.width(12.dp))

        Column(horizontalAlignment = Alignment.End) {
            Text(
                text = outboundLabel,
                style = VaneTypo.tabular(
                    size = 13.sp,
                    weight = FontWeight.Medium,
                    color = outboundColor,
                ),
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.widthIn(max = 168.dp),
            )
            Spacer(Modifier.height(3.dp))
            Text(
                text = "↓ ${VaneFormatters.formatBytes(conn.download)} · ↑ ${VaneFormatters.formatBytes(conn.upload)}",
                style = VaneTypo.tabular(size = 12.sp, color = colors.textMuted),
                maxLines = 1,
            )
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun ConnectionActionSheet(
    conn: ConnectionRecordDto,
    snapshot: SnapshotDto,
    onDismiss: () -> Unit,
    onAssignRoute: (matchToken: String, target: String) -> Unit,
    onCloseConn: () -> Unit,
) {
    val colors = VaneTheme.colors
    val matchOptions = remember(conn) {
        buildList {
            if (conn.domain.isNotBlank()) {
                val root = VaneFormatters.extractRootDomain(conn.domain)
                if (root.isNotBlank()) {
                    add("suffix:$root" to "域名 ($root)")
                }
                if (!conn.domain.equals(root, ignoreCase = true)) {
                    add("domain:${conn.domain}" to "子域")
                }
            }
            if (conn.app.isNotBlank()) {
                add("app:${conn.app}" to "此应用")
            }
            if (conn.ip.isNotBlank() && conn.domain.isBlank()) {
                val prefix = if (conn.ip.contains(':')) "/128" else "/32"
                add("cidr:${conn.ip}$prefix" to "此 IP")
            }
        }
    }

    var selectedMatch by remember(matchOptions) {
        mutableStateOf(matchOptions.firstOrNull()?.first.orEmpty())
    }

    val targetOptions = remember(snapshot.groups) {
        buildList {
            add("proxy" to "主出口")
            snapshot.groups
                .filter { !it.id.equals("proxy", ignoreCase = true) && !it.id.equals("auto", ignoreCase = true) && it.members.isNotEmpty() }
                .forEach { add(it.id to it.name) }
            add("direct" to "直连")
            add("block" to "拦截")
        }.distinctBy { it.first }
    }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = colors.sheetBg,
        shape = RoundedCornerShape(topStart = 24.dp, topEnd = 24.dp),
        contentWindowInsets = { WindowInsets(0, 0, 0, 0) },
        dragHandle = { VaneSheetDragHandle() },
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .imePadding()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 18.dp)
                .padding(bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            Column {
                Text(
                    text = UiHumanizers.displayConnectionHost(conn),
                    style = VaneTypo.tabular(size = 18.sp, weight = FontWeight.SemiBold, color = colors.textPrimary),
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                val meta = listOfNotNull(
                    conn.app.takeIf { it.isNotBlank() },
                    conn.destination.takeIf { it.isNotBlank() },
                ).joinToString(" · ")
                if (meta.isNotEmpty()) {
                    Spacer(Modifier.height(2.dp))
                    Text(
                        text = meta,
                        style = VaneTypo.tabular(size = 12.sp, color = colors.textMuted),
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }

            val leafOutboundLabel = remember(snapshot, conn) {
                UiHumanizers.displayConnectionOutbound(snapshot, conn)
            }
            val chainSummary = remember(snapshot, conn) {
                UiHumanizers.formatConnectionChain(snapshot, conn)
            }
            val chainColor = when (leafOutboundLabel) {
                "拦截" -> colors.danger
                "直连" -> colors.textSecondary
                else -> colors.textPrimary
            }
            VaneGroupedCard(inSheet = true) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 16.dp, vertical = 11.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        text = "出站链路",
                        style = VaneTypo.tabular(size = 14.sp, color = colors.textSecondary),
                    )
                    Spacer(Modifier.width(12.dp))
                    Text(
                        text = chainSummary,
                        style = VaneTypo.tabular(
                            size = 14.sp,
                            weight = FontWeight.Medium,
                            color = chainColor,
                        ),
                        textAlign = TextAlign.End,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                }
                VaneInsetDivider(startIndent = 16.dp, endIndent = 16.dp)
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 16.dp, vertical = 11.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        text = "流量",
                        style = VaneTypo.tabular(size = 14.sp, color = colors.textSecondary),
                    )
                    Spacer(Modifier.width(12.dp))
                    Text(
                        text = "↓ ${VaneFormatters.formatBytes(conn.download)} · ↑ ${VaneFormatters.formatBytes(conn.upload)}",
                        style = VaneTypo.tabular(size = 14.sp, color = colors.textPrimary),
                        textAlign = TextAlign.End,
                        maxLines = 1,
                        modifier = Modifier.weight(1f),
                    )
                }
            }

            if (matchOptions.size >= 2) {
                VaneSegmentedControl(
                    options = matchOptions,
                    selected = selectedMatch,
                    onSelect = { selectedMatch = it },
                    height = 34.dp,
                    modifier = Modifier.fillMaxWidth(),
                )
            }

            if (selectedMatch.isNotBlank()) {
                val parsed = UiHumanizers.humanizeSingleToken(selectedMatch)
                Column {
                    Text(
                        text = "将「${parsed.first}」设为分流指派",
                        style = VaneTypo.tabular(size = 12.sp, weight = FontWeight.Medium, color = colors.textSecondary),
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.padding(start = 16.dp, end = 16.dp, bottom = 6.dp),
                    )
                    VaneGroupedCard(inSheet = true) {
                        targetOptions.forEachIndexed { idx, (targetId, label) ->
                            val isBlock = targetId == "block"
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .height(48.dp)
                                    .clickable(role = Role.Button) {
                                        onAssignRoute(selectedMatch, targetId)
                                    }
                                    .padding(horizontal = 16.dp),
                                verticalAlignment = Alignment.CenterVertically,
                            ) {
                                RegionOrSemanticLead(
                                    codeOrId = targetId,
                                    fallbackName = label,
                                    tint = if (isBlock) colors.danger else colors.textSecondary,
                                )
                                Spacer(Modifier.width(12.dp))
                                Text(
                                    text = label,
                                    style = VaneTypo.tabular(
                                        size = 15.sp,
                                        color = if (isBlock) colors.danger else colors.textPrimary,
                                    ),
                                    modifier = Modifier.weight(1f),
                                )
                                Icon(
                                    imageVector = VaneIcons.ChevronRight,
                                    contentDescription = null,
                                    tint = colors.chevron,
                                    modifier = Modifier.size(15.dp),
                                )
                            }
                            if (idx < targetOptions.lastIndex) {
                                VaneInsetDivider(startIndent = 46.dp, endIndent = 16.dp)
                            }
                        }
                    }
                }
            }

            if (conn.active) {
                VaneGroupedCard(inSheet = true) {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .height(48.dp)
                            .clickable(role = Role.Button, onClick = onCloseConn),
                        contentAlignment = Alignment.Center,
                    ) {
                        Text(
                            text = "断开此连接",
                            style = VaneTypo.tabular(
                                size = 15.sp,
                                weight = FontWeight.Medium,
                                color = colors.danger,
                            ),
                        )
                    }
                }
            }
        }
    }
}
