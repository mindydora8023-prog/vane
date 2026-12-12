package dev.vane.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.vane.data.ConnectionRecordDto
import dev.vane.data.ConnectionsViewDto
import dev.vane.data.FoldPosture
import dev.vane.data.SnapshotDto
import dev.vane.data.VaneFormatters
import dev.vane.ui.components.VaneButton
import dev.vane.ui.components.VaneButtonStyle
import dev.vane.ui.components.VaneCard
import dev.vane.ui.components.VaneCompactButton
import dev.vane.ui.components.VaneCompactHeight
import dev.vane.ui.components.VaneFilterChip
import dev.vane.ui.components.VaneSearchBar
import dev.vane.ui.theme.VaneIcons
import dev.vane.ui.theme.VaneTheme
import dev.vane.ui.theme.VaneTypo

@OptIn(ExperimentalMaterial3Api::class)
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
    var selectedConnForRule by remember { mutableStateOf<ConnectionRecordDto?>(null) }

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
                    c.outbound.lowercase().contains(q) ||
                    c.rule.lowercase().contains(q)
            }
        }
    }

    val columns = if (posture == FoldPosture.INNER_LANDSCAPE) 2 else 1
    val rows = remember(filtered, columns) { filtered.chunked(columns) }

    LazyColumn(
        modifier = Modifier.fillMaxSize(),
        contentPadding = PaddingValues(if (posture == FoldPosture.OUTER_PORTRAIT) 12.dp else 14.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        item(key = "conn_toolbar") {
            VaneCard {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    VaneSearchBar(
                        query = searchQuery,
                        onQueryChange = { searchQuery = it },
                        placeholder = "筛选域名 / IP / 应用包名 / 出口",
                        modifier = Modifier.weight(1f),
                    )
                    VaneButton(
                        text = "断开全部",
                        enabled = connections.active.isNotEmpty(),
                        onClick = onCloseAllConnections,
                    )
                }
                Spacer(Modifier.height(8.dp))
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    VaneFilterChip(
                        label = "活动连接 ${connections.active.size}",
                        selected = !showClosed,
                        onClick = { showClosed = false },
                    )
                    VaneFilterChip(
                        label = "近期关闭 ${connections.closed.size}",
                        selected = showClosed,
                        onClick = { showClosed = true },
                    )
                    Text(
                        text = "点击任意连接可一键加入分流",
                        style = VaneTypo.tabular(size = 11.sp, color = colors.textMuted),
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier
                            .padding(start = 4.dp)
                            .weight(1f),
                    )
                }
            }
        }

        if (rows.isEmpty()) {
            item(key = "conn_empty") {
                VaneCard {
                    Text(
                        text = if (showClosed) "暂无近期关闭连接" else "当前无活动代理连接",
                        style = VaneTypo.tabular(size = 13.sp, weight = FontWeight.Medium, color = colors.textPrimary),
                    )
                    Spacer(Modifier.height(3.dp))
                    Text(
                        text = "开启隧道后访问网络，连接明细与所属应用包名将实时显示于此",
                        style = VaneTypo.tabular(size = 12.sp, color = colors.textSecondary),
                    )
                }
            }
        } else {
            items(items = rows, key = { it.first().id }) { row ->
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    row.forEach { conn ->
                        ConnectionItemCard(
                            conn = conn,
                            onOpenRulePicker = { selectedConnForRule = conn },
                            onClose = { onCloseConnection(conn.id) },
                            modifier = Modifier.weight(1f),
                        )
                    }
                    if (columns == 2 && row.size == 1) {
                        Spacer(Modifier.weight(1f))
                    }
                }
            }
        }
    }

    val targetConn = selectedConnForRule
    if (targetConn != null) {
        ConnectionQuickRuleSheet(
            conn = targetConn,
            snapshot = snapshot,
            onDismiss = { selectedConnForRule = null },
            onConfirm = { matchToken, target ->
                onQuickAssignRoute(listOf(matchToken), target)
                selectedConnForRule = null
            },
        )
    }
}

@Composable
private fun ConnectionItemCard(
    conn: ConnectionRecordDto,
    onOpenRulePicker: () -> Unit,
    onClose: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val colors = VaneTheme.colors
    val shape = RoundedCornerShape(10.dp)
    val chainText = if (conn.chains.isNotEmpty()) conn.chains.joinToString(" → ") else conn.outbound

    Column(
        modifier = modifier
            .fillMaxWidth()
            .clip(shape)
            .background(colors.surface)
            .border(1.dp, colors.border, shape)
            .clickable(onClick = onOpenRulePicker)
            .padding(horizontal = 12.dp, vertical = 10.dp),
    ) {
        // Line 1: Destination (weight(1f)) + Protocol badge + quick-rule / close buttons (no leading Spacer!)
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = conn.destination.ifBlank { conn.domain.ifBlank { conn.ip } },
                style = VaneTypo.asciiMono(size = 12.sp, weight = FontWeight.SemiBold, color = colors.textPrimary),
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f),
            )
            Spacer(Modifier.width(6.dp))
            Box(
                modifier = Modifier
                    .clip(RoundedCornerShape(4.dp))
                    .background(colors.raised)
                    .border(1.dp, colors.borderStrong, RoundedCornerShape(4.dp))
                    .padding(horizontal = 5.dp, vertical = 2.dp),
            ) {
                Text(
                    text = conn.network.uppercase(),
                    style = VaneTypo.asciiMono(size = 10.sp, color = colors.textSecondary),
                )
            }
            if (conn.active) {
                Spacer(Modifier.width(4.dp))
                Box(
                    modifier = Modifier
                        .size(VaneCompactHeight)
                        .clip(RoundedCornerShape(6.dp))
                        .clickable(onClick = onClose),
                    contentAlignment = Alignment.Center,
                ) {
                    Icon(
                        imageVector = VaneIcons.Close,
                        contentDescription = "断开连接",
                        tint = colors.textSecondary,
                        modifier = Modifier.size(14.dp),
                    )
                }
            }
        }

        Spacer(Modifier.height(5.dp))

        // Line 2: App package (if resolved) + outbound chain + traffic counters
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(modifier = Modifier.weight(1f)) {
                if (conn.app.isNotBlank()) {
                    Text(
                        text = conn.app,
                        style = VaneTypo.asciiMono(size = 11.sp, color = colors.accent),
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
                Text(
                    text = chainText.ifBlank { "direct" },
                    style = VaneTypo.tabular(size = 11.sp, color = colors.textSecondary),
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            Spacer(Modifier.width(8.dp))
            Text(
                text = "↓ ${VaneFormatters.formatBytes(conn.download)} · ↑ ${VaneFormatters.formatBytes(conn.upload)}",
                style = VaneTypo.tabular(size = 11.sp, weight = FontWeight.Medium, color = colors.textSecondary),
                maxLines = 1,
            )
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun ConnectionQuickRuleSheet(
    conn: ConnectionRecordDto,
    snapshot: SnapshotDto,
    onDismiss: () -> Unit,
    onConfirm: (matchToken: String, target: String) -> Unit,
) {
    val colors = VaneTheme.colors
    val matchCandidates = remember(conn) {
        buildList {
            if (conn.domain.isNotBlank()) {
                val root = VaneFormatters.extractRootDomain(conn.domain)
                if (root.isNotBlank()) add("suffix:$root" to "根域名后缀 ($root)")
                add("domain:${conn.domain}" to "精确域名 (${conn.domain})")
            }
            if (conn.app.isNotBlank()) {
                add("app:${conn.app}" to "此应用包名 (${conn.app})")
            }
            if (conn.ip.isNotBlank()) {
                val prefix = if (conn.ip.contains(':')) "/128" else "/32"
                add("cidr:${conn.ip}$prefix" to "目标 IP (${conn.ip})")
            }
        }
    }
    var selectedMatch by remember(matchCandidates) {
        mutableStateOf(matchCandidates.firstOrNull()?.first.orEmpty())
    }
    var selectedTarget by remember { mutableStateOf("proxy") }

    val targetOptions = remember(snapshot.groups) {
        buildList {
            add("proxy" to "主出口")
            add("direct" to "直连")
            add("block" to "拦截")
            snapshot.groups.filter { !it.id.equals("proxy", ignoreCase = true) }.forEach {
                add(it.id to it.name)
            }
        }.distinctBy { it.first }
    }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        containerColor = colors.surface,
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp)
                .padding(bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            Text(
                text = "从连接一键添加例外分流",
                style = VaneTypo.tabular(size = 15.sp, weight = FontWeight.SemiBold, color = colors.textPrimary),
            )
            Text(
                text = conn.destination,
                style = VaneTypo.asciiMono(size = 12.sp, color = colors.textSecondary),
            )

            Text(
                text = "选择匹配维度",
                style = VaneTypo.tabular(size = 12.sp, weight = FontWeight.Medium, color = colors.textSecondary),
            )
            matchCandidates.forEach { (token, desc) ->
                val chosen = selectedMatch == token
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(8.dp))
                        .background(if (chosen) colors.accentSoft else colors.raised)
                        .border(1.dp, if (chosen) colors.accent else colors.borderStrong, RoundedCornerShape(8.dp))
                        .clickable { selectedMatch = token }
                        .padding(horizontal = 12.dp, vertical = 9.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Column(modifier = Modifier.weight(1f)) {
                        Text(
                            text = token,
                            style = VaneTypo.asciiMono(size = 12.sp, weight = FontWeight.SemiBold, color = colors.textPrimary),
                        )
                        Text(
                            text = desc,
                            style = VaneTypo.tabular(size = 11.sp, color = colors.textSecondary),
                        )
                    }
                    if (chosen) {
                        Icon(
                            imageVector = VaneIcons.Check,
                            contentDescription = null,
                            tint = colors.accent,
                            modifier = Modifier.size(16.dp),
                        )
                    }
                }
            }

            Text(
                text = "指派出口",
                style = VaneTypo.tabular(size = 12.sp, weight = FontWeight.Medium, color = colors.textSecondary),
            )
            LazyRow(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                items(items = targetOptions, key = { it.first }) { (id, label) ->
                    VaneFilterChip(
                        label = label,
                        selected = selectedTarget == id,
                        onClick = { selectedTarget = id },
                    )
                }
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                VaneButton(
                    text = "取消",
                    onClick = onDismiss,
                    modifier = Modifier.weight(1f),
                )
                VaneButton(
                    text = "保存至 vane.yaml",
                    style = VaneButtonStyle.PRIMARY,
                    enabled = selectedMatch.isNotBlank(),
                    onClick = { onConfirm(selectedMatch, selectedTarget) },
                    modifier = Modifier.weight(1f),
                )
            }
        }
    }
}
