/*
 * Warp (C) 2019-2020 MinIO, Inc.
 *
 * This program is free software: you can redistribute it and/or modify
 * it under the terms of the GNU Affero General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * This program is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU Affero General Public License for more details.
 *
 * You should have received a copy of the GNU Affero General Public License
 * along with this program.  If not, see <http://www.gnu.org/licenses/>.
 */

package generator

import (
	"errors"
	"fmt"
	"math/rand"
	"path"
	"strings"

	hist "github.com/jfsmig/prng/histogram"
)

// maxObjectNameLen is the maximum object key length supported by S3.
const maxObjectNameLen = 1024

// minObjectNameLen is the shortest name the "<counter>.<random>.rnd" format
// can produce with a single digit counter.
const minObjectNameLen = len("1.") + 1 + len(".rnd")

// Options provides options.
// Use WithXXX functions to set them.
type Options struct {
	src          func(o Options) (Source, error)
	customPrefix string
	random       RandomOpts
	minSize      int64
	totalSize    int64
	randomPrefix int
	randSize     bool
	objNameLen   int
	randObjLen   bool

	// Activates the use of a distribution of sizes
	flagSizesDistribution bool
	sizesDistribution     hist.Int64Distribution
}

// OptionApplier allows to abstract generator options.
type OptionApplier interface {
	Apply() Option
}

// getSize will return a size for an object.
func (o Options) getSize(rng *rand.Rand) int64 {
	if o.flagSizesDistribution {
		return o.sizesDistribution.Poll(rng)
	}
	if !o.randSize {
		return o.totalSize
	}
	return GetExpRandSize(rng, o.minSize, o.totalSize)
}

// GeneratePrefix returns a prefix string based on the configured options.
// If randomPrefix > 0, a random subdirectory of that length is added under customPrefix.
// Otherwise, customPrefix is returned as-is.
func (o Options) GeneratePrefix() string {
	if o.randomPrefix <= 0 {
		return o.customPrefix
	}
	b := make([]byte, o.randomPrefix)
	rng := rand.New(rand.NewSource(int64(rand.Uint64())))
	randASCIIBytes(b, rng)
	return path.Join(o.customPrefix, string(b))
}

// getObjectName returns the key portion of an object name generated according
// to the configured options. The returned key never includes the prefix.
// The name keeps the default "<counter>.<random>.rnd" format; only the length
// of the random part is adjusted to honor the requested total length.
func (o Options) getObjectName(counter uint64, prefix string, rng *rand.Rand) string {
	overhead := 0
	if prefix != "" {
		overhead = len(prefix) + 1
	}
	counterStr := fmt.Sprintf("%d.", counter)
	// Length taken by the fixed parts "<counter>." and ".rnd".
	fixed := len(counterStr) + len(".rnd")

	keyLen := o.objNameLen - overhead
	if o.randObjLen {
		keyLen = minObjectNameLen + rng.Intn(maxObjectNameLen-overhead-minObjectNameLen+1)
	}
	randLen := keyLen - fixed
	if randLen < 0 {
		// The counter outgrew the requested length; keep the format and
		// let the name be longer than requested.
		randLen = 0
	}
	b := make([]byte, randLen)
	randASCIIBytes(b, rng)
	return counterStr + string(b) + ".rnd"
}

// prefixLength reports the length of the prefix that will be generated.
func (o Options) prefixLength() int {
	if o.randomPrefix <= 0 {
		return len(o.customPrefix)
	}
	return len(path.Join(o.customPrefix, strings.Repeat("a", o.randomPrefix)))
}

// validate checks the combinations of options after all options have been applied.
func (o Options) validate() error {
	if o.objNameLen > 0 && o.randObjLen {
		return errors.New("obj.len and obj.randlen cannot be used together")
	}
	overhead := o.prefixLength()
	if overhead > 0 {
		overhead++
	}
	if o.objNameLen > 0 && o.objNameLen <= overhead+minObjectNameLen {
		return fmt.Errorf("obj.len must be at least %d with the configured prefix", overhead+minObjectNameLen+1)
	}
	if o.randObjLen && overhead >= maxObjectNameLen {
		return errors.New("prefix is too long for random object name lengths")
	}
	return nil
}

func defaultOptions() Options {
	o := Options{
		src:          newRandom,
		totalSize:    1 << 20,
		random:       randomOptsDefaults(),
		randomPrefix: 0,
	}
	return o
}

func WithSizeHistograms(encoded string) Option {
	return func(o *Options) error {
		var err error
		o.sizesDistribution, err = hist.ParseCSV(encoded)
		if err != nil {
			return err
		}
		o.flagSizesDistribution = true
		return nil
	}
}

// WithMinMaxSize sets the min and max size of the generated data.
func WithMinMaxSize(minSize, maxSize int64) Option {
	return func(o *Options) error {
		if minSize <= 0 {
			return errors.New("WithMinMaxSize: minSize must be >= 0")
		}
		if maxSize < 0 {
			return errors.New("WithMinMaxSize: maxSize must be > 0")
		}
		if minSize > maxSize {
			return errors.New("WithMinMaxSize: minSize must be < maxSize")
		}
		if o.randSize && maxSize < 256 {
			return errors.New("WithMinMaxSize: random sized objects should be at least 256 bytes")
		}

		o.totalSize = maxSize
		o.minSize = minSize
		return nil
	}
}

// WithSize sets the size of the generated data.
func WithSize(n int64) Option {
	return func(o *Options) error {
		if n <= 0 {
			return errors.New("WithSize: size must be > 0")
		}
		if o.randSize && o.totalSize < 256 {
			return errors.New("WithSize: random sized objects should be at least 256 bytes")
		}

		o.totalSize = n
		return nil
	}
}

// WithRandomSize will randomize the size from 1 byte to the total size set.
func WithRandomSize(b bool) Option {
	return func(o *Options) error {
		if b && o.totalSize > 0 && o.totalSize < 256 {
			return errors.New("WithRandomSize: Random sized objects should be at least 256 bytes")
		}
		o.randSize = b
		return nil
	}
}

// WithCustomPrefix adds custom prefix under bucket where all warp content is created.
func WithCustomPrefix(prefix string) Option {
	return func(o *Options) error {
		o.customPrefix = prefix
		return nil
	}
}

// WithPrefixSize sets prefix size.
func WithPrefixSize(n int) Option {
	return func(o *Options) error {
		if n < 0 {
			return errors.New("WithPrefixSize: size must be >= 0 and <= 16")
		}
		if n > 16 {
			return errors.New("WithPrefixSize: size must be >= 0 and <= 16")
		}
		o.randomPrefix = n
		return nil
	}
}

// WithObjNameLength sets a fixed total object name length, including the prefix.
func WithObjNameLength(n int) Option {
	return func(o *Options) error {
		if n <= 0 {
			return errors.New("WithObjNameLength: length must be > 0")
		}
		if n > maxObjectNameLen {
			return fmt.Errorf("WithObjNameLength: length must be <= %d", maxObjectNameLen)
		}
		if o.randObjLen {
			return errors.New("obj.len and obj.randlen cannot be used together")
		}
		o.objNameLen = n
		return nil
	}
}

// WithRandomObjNameLength randomizes the total object name length between 1 and 1024.
func WithRandomObjNameLength(b bool) Option {
	return func(o *Options) error {
		if b && o.objNameLen > 0 {
			return errors.New("obj.len and obj.randlen cannot be used together")
		}
		o.randObjLen = b
		return nil
	}
}
