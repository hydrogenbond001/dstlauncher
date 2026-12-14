package web

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type clusterSpec struct {
	DisplayName string
	Root        string
	ClusterName string
	Token       string
	GameMode    string
	MaxPlayers  int
	PvP         bool
	Password    string
	MasterPort  int
	CavesPort   int
	ShardPort   int
	EnableCaves bool
}

func createCluster(spec clusterSpec) (string, error) {
	root := strings.TrimSpace(spec.Root)
	name := strings.TrimSpace(spec.ClusterName)
	if root == "" {
		return "", fmt.Errorf("集群根目录不能为空")
	}
	if name == "" {
		name = "Cluster_2"
	}
	if name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return "", fmt.Errorf("集群文件夹名不能包含路径分隔符")
	}
	if spec.MaxPlayers == 0 {
		spec.MaxPlayers = 6
	}
	if spec.MaxPlayers < 1 || spec.MaxPlayers > 64 {
		return "", fmt.Errorf("最大玩家数需在 1-64 之间")
	}
	if spec.GameMode == "" {
		spec.GameMode = "survival"
	}
	switch spec.GameMode {
	case "survival", "endless", "wilderness":
	default:
		return "", fmt.Errorf("游戏模式必须是 survival / endless / wilderness")
	}
	if spec.MasterPort == 0 {
		spec.MasterPort = 10999
	}
	if spec.CavesPort == 0 {
		spec.CavesPort = 10998
	}
	if spec.ShardPort == 0 {
		spec.ShardPort = 10888
	}
	ports := []int{spec.MasterPort, spec.ShardPort}
	if spec.EnableCaves {
		ports = append(ports, spec.CavesPort)
	}
	// Duplicate ports are surfaced as a red hint in the UI instead of blocking
	// creation: staging several clusters and fixing the port before starting is
	// a normal workflow. Out-of-range ports are still a hard error.
	for _, port := range ports {
		if port < 1 || port > 65535 {
			return "", fmt.Errorf("端口无效: %d", port)
		}
	}

	clusterDir, err := freeClusterDir(root, name)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(clusterDir, 0o755); err != nil {
		return "", err
	}
	cleanup := func() { _ = os.RemoveAll(clusterDir) }

	write := func(rel, content string) error {
		path := filepath.Join(clusterDir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		return os.WriteFile(path, []byte(content), 0o644)
	}

	clusterINI := fmt.Sprintf(`[GAMEPLAY]
game_mode = %s
max_players = %d
pvp = %t
pause_when_empty = true

[NETWORK]
cluster_name = %s
cluster_description =
cluster_password = %s
cluster_intention = cooperative
offline_cluster = false
cluster_language = zh

[MISC]
console_enabled = true

[SHARD]
shard_enabled = %t
bind_ip = 127.0.0.1
master_ip = 127.0.0.1
master_port = %d
cluster_key = defaultPass
`, spec.GameMode, spec.MaxPlayers, spec.PvP, iniValue(spec.DisplayName), iniValue(spec.Password), spec.EnableCaves, spec.ShardPort)
	if err := write("cluster.ini", clusterINI); err != nil {
		cleanup()
		return "", err
	}
	masterINI := fmt.Sprintf(`[NETWORK]
server_port = %d

[SHARD]
is_master = true

[ACCOUNT]
encode_user_path = true
`, spec.MasterPort)
	if err := write(filepath.Join("Master", "server.ini"), masterINI); err != nil {
		cleanup()
		return "", err
	}
	if err := write(filepath.Join("Master", "worldgenoverride.lua"), `return {
  override_enabled = true,
  preset = "SURVIVAL_TOGETHER",
}
`); err != nil {
		cleanup()
		return "", err
	}
	if spec.EnableCaves {
		cavesINI := fmt.Sprintf(`[NETWORK]
server_port = %d

[SHARD]
is_master = false
name = Caves

[ACCOUNT]
encode_user_path = true
`, spec.CavesPort)
		if err := write(filepath.Join("Caves", "server.ini"), cavesINI); err != nil {
			cleanup()
			return "", err
		}
		if err := write(filepath.Join("Caves", "worldgenoverride.lua"), `return {
  override_enabled = true,
  preset = "DST_CAVE",
}
`); err != nil {
			cleanup()
			return "", err
		}
	}
	token := strings.TrimRight(strings.TrimSpace(spec.Token), "\r\n")
	if token != "" {
		token += "\n"
	}
	if err := write("cluster_token.txt", token); err != nil {
		cleanup()
		return "", err
	}
	if err := write("adminlist.txt", ""); err != nil {
		cleanup()
		return "", err
	}
	return clusterDir, nil
}

func iniValue(v string) string {
	v = strings.ReplaceAll(v, "\r", " ")
	return strings.ReplaceAll(v, "\n", " ")
}

var trailingNumRe = regexp.MustCompile(`^(.*?)(\d*)$`)

// freeClusterDir keeps the requested folder when possible and otherwise steps
// Cluster_2 -> Cluster_3 -> ..., so clicking "新建" twice with defaults left
// alone does not fail with 目录已存在.
func freeClusterDir(root, name string) (string, error) {
	first := filepath.Join(root, name)
	if _, err := os.Stat(first); err != nil {
		if os.IsNotExist(err) {
			return first, nil
		}
		return "", err
	}
	m := trailingNumRe.FindStringSubmatch(name)
	prefix, digits := name, ""
	if m != nil {
		prefix, digits = m[1], m[2]
	}
	start := 2
	if n, err := strconv.Atoi(digits); err == nil && n > 0 {
		start = n + 1
	}
	for i := start; i < start+200; i++ {
		candidate := filepath.Join(root, fmt.Sprintf("%s%d", prefix, i))
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("根目录下没有可用的集群文件夹（%s 已被占用）", name)
}

// nextDisplayName returns the first free 服务器N label, so the name field can be
// left blank and still produce distinguishable instances.
func nextDisplayName(taken []string) string {
	used := make(map[string]bool, len(taken))
	for _, t := range taken {
		used[strings.TrimSpace(t)] = true
	}
	for i := 1; i <= 500; i++ {
		candidate := fmt.Sprintf("服务器%d", i)
		if !used[candidate] {
			return candidate
		}
	}
	return fmt.Sprintf("服务器-%d", time.Now().Unix())
}
