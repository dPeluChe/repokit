package leftovers

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	projectLabel = "com.docker.compose.project"
	folderLabel  = "com.docker.compose.project.working_dir"
	noNameLabel  = "com.docker.volume.anonymous"
)

type container struct {
	Name    string
	Created time.Time
	State   struct {
		Running, Paused, Restarting bool
		FinishedAt                  time.Time
	}
	Config struct{ Labels map[string]string }
	Mounts []struct{ Type, Name, Destination string }
	SizeRw int64
}

func (c container) alive() bool { return c.State.Running || c.State.Paused || c.State.Restarting }

func (c container) uses(volume string) bool {
	return slices.ContainsFunc(c.Mounts, func(m struct{ Type, Name, Destination string }) bool { return m.Type == "volume" && m.Name == volume })
}

type volume struct {
	Name      string
	CreatedAt time.Time
	Labels    map[string]string
	size      int64
}

func (v volume) noName() bool { _, ok := v.Labels[noNameLabel]; return ok }

type network struct {
	Name   string
	Labels map[string]string
}

// Docker is what this machine has in it, whoever it belongs to.
type Docker struct {
	containers []container
	volumes    []volume
	networks   []network
	claimed    map[string]bool // what some repo took, by kind and name
}

// ReadDocker fails when Docker is not there or does not answer: that is not the same as nothing to clean.
func ReadDocker() (*Docker, error) {
	ctx, stop := context.WithTimeout(context.Background(), 30*time.Second)
	defer stop()
	if _, err := exec.LookPath("docker"); err != nil {
		return nil, errors.New("it is not installed")
	}
	d := &Docker{claimed: map[string]bool{}}
	var sizes []struct{ Name, Size string }
	err := errors.Join(
		inspect(ctx, &d.containers, []string{"ps", "-aq", "--no-trunc"}, "container", "inspect", "--size"),
		inspect(ctx, &d.volumes, []string{"volume", "ls", "-q"}, "volume", "inspect"),
		inspect(ctx, &d.networks, []string{"network", "ls", "-q", "--no-trunc", "--filter", "label=" + projectLabel}, "network", "inspect"),
	)
	if err != nil {
		return nil, errors.New("it does not answer")
	}
	if out, err := exec.CommandContext(ctx, "docker", "system", "df", "-v", "--format", "{{json .Volumes}}").Output(); err == nil {
		_ = json.Unmarshal(out, &sizes) // with no sizes the list is still right
	}
	for _, s := range sizes {
		if i := slices.IndexFunc(d.volumes, func(v volume) bool { return v.Name == s.Name }); i >= 0 {
			d.volumes[i].size = bytes(s.Size)
		}
	}
	return d, nil
}

// inspect reads all that a list names. One that went away in between is an error for docker, and the others still come.
func inspect(ctx context.Context, into any, list []string, show ...string) error {
	out, err := exec.CommandContext(ctx, "docker", list...).Output()
	names := strings.Fields(string(out))
	if err != nil || len(names) == 0 {
		return err
	}
	out, err = exec.CommandContext(ctx, "docker", append(show, names...)...).Output()
	if json.Unmarshal(out, into) == nil {
		return nil
	}
	return errors.Join(err, errors.New("no answer"))
}

// bytes reads the sizes of docker: 2.949GB, 98.3kB, 0B.
func bytes(s string) int64 {
	number := strings.TrimRight(s, "kKMGTB")
	n, err := strconv.ParseFloat(number, 64)
	if err != nil {
		return 0
	}
	return int64(n * map[string]float64{"B": 1, "kB": 1e3, "KB": 1e3, "MB": 1e6, "GB": 1e9, "TB": 1e12}[s[len(number):]])
}

// Of is what the repo left and nothing runs on: its own, and what only looks like its own. causes says which of its
// containers makes volumes with no name.
func (d *Docker) Of(r Repo) (own, maybe []Thing, causes []string) {
	add := func(c claim, t Thing) {
		if c == proof {
			own = append(own, t)
		} else {
			maybe = append(maybe, t)
		}
	}
	projects := map[string]claim{} // by what its containers say
	running := map[string]bool{}
	claims := make([]claim, len(d.containers))
	for i, c := range d.containers {
		name := c.Config.Labels[projectLabel]
		claims[i] = r.claims(c.Config.Labels[folderLabel], name)
		if before, ok := projects[name]; name != "" && (!ok || claims[i] < before) { // two repos with one name: no proof
			projects[name] = claims[i]
		}
		running[name] = running[name] || c.alive()
	}
	for i, c := range d.containers {
		if claims[i] == none {
			continue
		}
		name := strings.TrimPrefix(c.Name, "/")
		d.claimed["container "+name] = true
		t := Thing{Name: "container " + name, Size: d.weight(c), Command: "docker rm -v " + name}
		if claims[i] == proof {
			causes = append(causes, d.unnamed(c, name)...)
		}
		if c.alive() {
			continue
		}
		t.Why = c.idle()
		if claims[i] == clue {
			t.Why += ", started from " + c.Config.Labels[folderLabel]
		}
		add(claims[i], t)
	}
	// a volume or a network says the name of its project and not the folder: two projects can have one name
	claimOf := func(labels map[string]string) claim {
		name := labels[projectLabel]
		if c, ok := projects[name]; ok && name != "" {
			return min(c, clue)
		}
		return r.claims("", name)
	}
	for _, v := range d.volumes {
		c := claimOf(v.Labels)
		var by []string
		alive := false
		for i, u := range d.containers {
			if u.uses(v.Name) { // who uses it says more than its name, and one of somebody else is enough to leave it
				says := claims[i]
				if name := v.Labels[projectLabel]; name == "" || name != u.Config.Labels[projectLabel] {
					says = min(says, clue) // made by another project, or by hand: to use it is not to own it
				}
				if len(by) == 0 || says < c {
					c = says
				}
				by, alive = append(by, strings.TrimPrefix(u.Name, "/")), alive || u.alive()
			}
		}
		if c == none || v.noName() && len(by) > 0 {
			continue
		}
		d.claimed["volume "+v.Name] = true
		if alive {
			continue
		}
		t := Thing{Name: "volume " + v.Name, Size: v.size, Command: "docker volume rm " + v.Name, Why: v.use(by)}
		if c == clue {
			t.Why += from(v.Labels)
		}
		add(c, t)
	}
	for _, n := range d.networks {
		if c := claimOf(n.Labels); c != none && !running[n.Labels[projectLabel]] {
			add(c, Thing{Name: "network " + n.Name, Why: "nothing runs on it", Command: "docker network rm " + n.Name})
		}
	}
	slices.SortStableFunc(own, bySize)
	slices.SortStableFunc(maybe, bySize)
	return own, maybe, causes
}

// weight is a container with its volumes that have no name: `docker rm -v` takes them too.
func (d *Docker) weight(c container) int64 {
	n := c.SizeRw
	for _, v := range d.volumes {
		if v.noName() && c.uses(v.Name) {
			n += v.size
		}
	}
	return n
}

// unnamed are the folders that a container keeps in a volume with a hash for a name: the next container starts
// another one, and nobody can tell whose the old one was.
func (d *Docker) unnamed(c container, name string) (out []string) {
	for _, m := range c.Mounts {
		if i := slices.IndexFunc(d.volumes, func(v volume) bool { return v.Name == m.Name && v.noName() }); m.Type == "volume" && i >= 0 {
			out = append(out, name+" keeps "+m.Destination+" in a volume with no name ("+Human(d.volumes[i].size)+"): give it one in the compose file")
		}
	}
	return out
}

// Loose is what nothing runs on, no repo asked about claimed and no other folder explains. A volume of a compose
// project comes only with all: for one repo, it is just somebody else's.
func (d *Docker) Loose(all bool) (out []Thing) {
	loose := func(c container) bool {
		return !c.alive() && !d.claimed["container "+strings.TrimPrefix(c.Name, "/")] && checkout(c.Config.Labels[folderLabel]) == "" &&
			(all || c.Config.Labels[projectLabel] == "")
	}
	for _, c := range d.containers {
		if loose(c) {
			out = append(out, Thing{Name: "container " + strings.TrimPrefix(c.Name, "/"), Size: d.weight(c), Why: c.idle() + from(c.Config.Labels)})
		}
	}
	for _, v := range d.volumes {
		by, others := d.users(v.Name, loose)
		if d.claimed["volume "+v.Name] || others || v.noName() && len(by) > 0 || !all && len(by) == 0 && v.Labels[projectLabel] != "" {
			continue
		}
		out = append(out, Thing{Name: "volume " + v.Name, Size: v.size, Why: v.use(by) + from(v.Labels)})
	}
	slices.SortStableFunc(out, bySize)
	return out
}

// users are the containers that have a volume, when all of them are of this kind.
func (d *Docker) users(volume string, kind func(container) bool) (by []string, others bool) {
	for _, c := range d.containers {
		if c.uses(volume) {
			by, others = append(by, strings.TrimPrefix(c.Name, "/")), others || !kind(c)
		}
	}
	return by, others
}

func (v volume) use(by []string) string {
	if len(by) > 0 {
		return "used by " + strings.Join(by, ", ") + ", to delete first"
	}
	return "used by nothing, created " + ago(v.CreatedAt)
}

func (c container) idle() string {
	if c.State.FinishedAt.Year() < 2000 {
		return "never started, created " + ago(c.Created)
	}
	return "stopped " + ago(c.State.FinishedAt)
}

func from(labels map[string]string) string {
	if folder := labels[folderLabel]; folder != "" {
		return ", started from " + folder
	}
	if name := labels[projectLabel]; name != "" {
		return ", of the compose project " + name
	}
	return ""
}
